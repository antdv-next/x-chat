package host

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func lifecycleSpace(t *testing.T, api *API, approval bool) Space {
	t.Helper()
	sp, err := api.CreateSpace(SpaceInput{
		Name: "my-project", LeaderMode: "bot", LeadBotID: "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe", "bot-qa"}, ApproveDispatch: approval,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

// Keep selected RPCs pending while still reading subsequent calls. This models
// sidecar open/prompt work that can outlive cancellation of its Go RPC waiter.
func lifecycleSidecar(t *testing.T, h *Host, held map[string]bool) (<-chan frame, func(frame)) {
	t.Helper()
	reader, writer := io.Pipe()
	sc := &sidecarProc{stdin: writer, pending: map[int64]chan rpcResponse{}, dead: make(chan struct{})}
	calls := make(chan frame, 32)
	respond := func(f frame) {
		sc.mu.Lock()
		ch := sc.pending[f.ID]
		delete(sc.pending, f.ID)
		sc.mu.Unlock()
		if ch != nil {
			ch <- rpcResponse{Result: json.RawMessage(`{"acpSessionId":"my-project-session"}`)}
		}
	}
	go func() {
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			var f frame
			if json.Unmarshal(scanner.Bytes(), &f) != nil {
				continue
			}
			calls <- f
			if !held[f.Method] {
				respond(f)
			}
		}
	}()
	h.scMu.Lock()
	h.sc = sc
	h.scMu.Unlock()
	t.Cleanup(func() {
		h.scMu.Lock()
		h.sc = nil
		h.scMu.Unlock()
		_ = writer.Close()
		_ = reader.Close()
	})
	return calls, respond
}

func lifecycleCall(t *testing.T, calls <-chan frame, method, key string) frame {
	t.Helper()
	select {
	case f := <-calls:
		var params map[string]any
		_ = json.Unmarshal(f.Params, &params)
		if f.Method != method || params["key"] != key {
			t.Fatalf("got %s %v, want %s %s", f.Method, params, method, key)
		}
		return f
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", method)
		return frame{}
	}
}

func assertSpaceReplacement(t *testing.T, store *spaceStore, spaceID string, previousIDs ...string) SpaceSession {
	t.Helper()
	sp, ok := store.get(spaceID)
	if !ok {
		t.Fatal("space disappeared during session replacement")
	}
	var active SpaceSession
	count := 0
	for _, sess := range sp.Sessions {
		if !sess.Archived {
			active = sess
			count++
		}
	}
	if count != 1 || active.ID == "" || sp.ActiveSessionID != active.ID || sp.Preview != "" || active.Preview != "" {
		t.Fatalf("expected one empty active replacement: %+v", sp)
	}
	for _, id := range previousIDs {
		if active.ID == id {
			t.Fatalf("replacement reused previous session %s", id)
		}
	}
	if !spaceDefaultSessionNameRe.MatchString(active.Name) {
		t.Fatalf("replacement name = %q", active.Name)
	}
	runKey := spaceRunKey(spaceID, active.ID)
	if store.latestSeq(runKey) != 0 || len(store.transcript(runKey)) != 0 {
		t.Fatal("replacement inherited transcript or sequence")
	}
	for _, botID := range sp.MemberBotIDs {
		if state := store.memberState(spaceID, active.ID, botID); state != (SpaceMemberState{BotID: botID}) {
			t.Fatalf("replacement inherited member state: %+v", state)
		}
	}
	return active
}

func TestSpaceLifecycleDeleteClosesRunningAndConnecting(t *testing.T) {
	for _, tc := range []struct{ connecting, sole bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		t.Run(fmt.Sprintf("connecting=%t/sole=%t", tc.connecting, tc.sole), func(t *testing.T) {
			connecting := tc.connecting
			h, api := newTestSpaceHost(t)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			h.presets = []preset{{ID: "claude-code", Name: "my-agent", Command: exe, Probe: exe}}
			sp := lifecycleSpace(t, api, true)
			sid := sp.ActiveSessionID
			if !tc.sole {
				if _, err := api.NewSpaceSession(sp.ID, "my-second-session"); err != nil {
					t.Fatal(err)
				}
			}
			runKey := spaceRunKey(sp.ID, sid)
			key := spaceSessionKey(sp.ID, sid, "bot-lead")
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(runKey)
			if !connecting {
				seedReadySession(rt, "bot-lead")
			}
			h.spaceMu.Unlock()
			calls, respond := lifecycleSidecar(t, h, map[string]bool{"open": true, "prompt": true, "close": true})
			h.launchSpaceBot(sp.ID, sid, func(release func()) {
				h.invokeSpaceBotWithRelease(context.Background(), sp.ID, sid, "bot-lead", "run-live", "lead", "my-task", nil, 0, "", "", 0, 0, "my-chain", release)
			})
			method := "prompt"
			if connecting {
				method = "open"
			}
			inflight := lifecycleCall(t, calls, method, key)
			h.spaceMu.Lock()
			rt.sessions["bot-lead"].queue = []*spaceInvoke{{spaceID: sp.ID, sessionID: sid, botID: "bot-lead", runID: "my-queued-run"}}
			rt.batches["my-batch"] = &spaceDispatchBatch{results: map[string]*spaceDispatchResult{"run-live": {}}, order: []string{"run-live"}}
			rt.pendingDispatches["my-proposal"] = &spacePendingDispatch{}
			h.spaceMu.Unlock()
			deleted := make(chan error, 1)
			go func() { deleted <- api.DeleteSpaceSession(sp.ID, sid) }()
			closeCall := lifecycleCall(t, calls, "close", key)
			defer respond(closeCall)

			// The runtime must remain as a tombstone until close is acknowledged.
			h.spaceMu.Lock()
			closing := h.spaceRuntimes[runKey] == rt && rt.closing && rt.cancelGen == 1
			h.spaceMu.Unlock()
			if !closing || !h.spaces.hasSession(sp.ID, sid) {
				t.Fatal("runtime/data removed before real session close")
			}
			stale := &spaceRun{spaceID: sp.ID, sessionID: sid, botID: "bot-lead", runID: "run-live", isLead: true}
			h.pumpSpaceQueue(sp.ID, sid, "bot-lead")
			h.finishSpaceRun(sp.ID, sid, "bot-lead", Event{"stopReason": "end_turn"})
			h.completeBatchWorker(sp.ID, sid, "my-batch", "run-live", "late", "")
			h.scheduleSpaceEmptyRetry(stale, now())
			if h.proposeSpaceDispatch(rt, stale, []SpaceDispatchEntry{{RunID: "late", BotID: "bot-fe", Task: "my-task"}}) {
				t.Fatal("closing runtime accepted proposal")
			}
			h.invokeSpaceBot(context.Background(), sp.ID, sid, "bot-lead", "late", "lead", "my-task", nil, 0, "", "", 0, currentSpaceCancelGen, "my-chain")
			if res := h.requestSpaceWake(spaceWakeRequest{Key: key, To: "bot-fe", Reason: "my-task"}); res.OK {
				t.Fatal("closing runtime accepted wake")
			}
			respond(inflight) // a late sidecar response must not restore the claim
			respond(closeCall)
			select {
			case err := <-deleted:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("delete did not finish")
			}
			h.spaceRunWG.Wait()

			// Late work must neither recreate runtime/data nor issue another RPC.
			h.spaceAgentEvents(sp.ID, sid, "bot-lead", []Event{{"type": "message_delta", "text": "late"}})
			h.spaceSessionClosed(sp.ID, sid, "bot-lead", "late")
			h.finishSpaceRun(sp.ID, sid, "bot-lead", Event{"stopReason": "end_turn"})
			h.scheduleSpaceEmptyRetry(stale, now())
			h.launchSpaceDispatchEntries(sp.ID, sid, "late", "bot-lead", "my-leader", 1, "my-chain", 0, []SpaceDispatchEntry{{RunID: "late", BotID: "bot-fe", Task: "my-task"}})
			h.launchSpaceBot(sp.ID, sid, func(func()) { t.Error("deleted session launched a bot") })
			h.spaces.setMemberState(sp.ID, sid, "bot-lead", func(s *SpaceMemberState) { s.AcpSessionID = "late" })
			h.spaces.flush()
			h.spaceMu.Lock()
			_, present := h.spaceRuntimes[runKey]
			h.spaceMu.Unlock()
			if present || h.spaces.hasSession(sp.ID, sid) {
				t.Fatal("deleted session was resurrected")
			}
			if _, err := os.Stat(h.spaces.sessionDir(sp.ID, sid)); !os.IsNotExist(err) {
				t.Fatalf("deleted data directory recreated: %v", err)
			}
			if tc.sole {
				assertSpaceReplacement(t, h.spaces, sp.ID, sid)
			}
			select {
			case f := <-calls:
				t.Fatalf("unexpected late RPC: %s", f.Method)
			default:
			}
		})
	}
}

func TestSpaceLifecycleDeleteStopsPreparedPrompt(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := lifecycleSpace(t, api, false)
	sid := sp.ActiveSessionID
	if _, err := api.NewSpaceSession(sp.ID, "my-second-session"); err != nil {
		t.Fatal(err)
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(spaceRunKey(sp.ID, sid))
	seedReadySession(rt, "bot-lead")
	h.spaceMu.Unlock()
	prepared, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(resume) }) }
	defer release()
	h.opts.Push = func(p Push) {
		for _, e := range p.Events {
			if e["type"] == "bot_run_start" {
				close(prepared)
				<-resume
			}
		}
	}
	calls, _ := lifecycleSidecar(t, h, nil)
	h.launchSpaceBot(sp.ID, sid, func(release func()) {
		h.invokeSpaceBotWithRelease(context.Background(), sp.ID, sid, "bot-lead", "my-run", "lead", "my-task", nil, 0, "", "", 0, 0, "my-chain", release)
	})
	select {
	case <-prepared:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt was not prepared")
	}
	deleted := make(chan error, 1)
	go func() { deleted <- api.DeleteSpaceSession(sp.ID, sid) }()
	select {
	case <-rt.closeCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("deletion did not freeze the runtime")
	}
	release()
	lifecycleCall(t, calls, "close", spaceSessionKey(sp.ID, sid, "bot-lead"))
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	h.spaceRunWG.Wait()
	select {
	case f := <-calls:
		t.Fatalf("prepared prompt escaped deletion: %s", f.Method)
	default:
	}
}

func TestSpaceLifecycleDeleteValidationHasNoSideEffects(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := lifecycleSpace(t, api, true)
	sid := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sid)
	var cancelled atomic.Bool
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	sess := seedReadySession(rt, "bot-lead")
	sess.status = "running"
	sess.activeRun = &spaceRun{runID: "my-run"}
	sess.queue = []*spaceInvoke{{runID: "my-queued-run"}}
	connecting := seedReadySession(rt, "bot-fe")
	connecting.status = "connecting"
	connecting.connecting = make(chan struct{})
	connecting.connectCancel = func() { cancelled.Store(true) }
	rt.batches["my-batch"] = &spaceDispatchBatch{}
	rt.pendingDispatches["my-proposal"] = &spacePendingDispatch{}
	h.spaceMu.Unlock()
	calls := captureSpacePrompts(t, h)
	for _, target := range []struct{ spaceID, sessionID string }{
		{sp.ID, "my-missing-session"},
		{sp.ID, ""},
		{sp.ID, "../" + sid},
		{"my-missing-space", sid},
		{"", sid},
	} {
		if err := api.DeleteSpaceSession(target.spaceID, target.sessionID); err == nil {
			t.Fatalf("delete %+v unexpectedly succeeded", target)
		}
	}
	h.spaceMu.Lock()
	unchanged := h.spaceRuntimes[runKey] == rt && !rt.closing && rt.cancelGen == 0 &&
		rt.sessions["bot-lead"] == sess && sess.activeRun != nil && len(sess.queue) == 1 &&
		connecting.connecting != nil && len(rt.batches) == 1 && len(rt.pendingDispatches) == 1
	h.spaceMu.Unlock()
	if !unchanged || cancelled.Load() || !h.spaces.hasSession(sp.ID, sid) {
		t.Fatal("failed deletion changed live session state")
	}
	select {
	case call := <-calls:
		t.Fatalf("failed deletion sent RPC: %v", call)
	default:
	}
}

func TestSpaceLifecycleConcurrentDeleteCreatesOneReplacement(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(fmt.Sprintf("duplicate=%t", duplicate), func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp := lifecycleSpace(t, api, false)
			ids := []string{sp.ActiveSessionID, sp.ActiveSessionID}
			wantSuccess := 1
			if !duplicate {
				second, err := api.NewSpaceSession(sp.ID, "my-second-session")
				if err != nil {
					t.Fatal(err)
				}
				ids[1] = second.ID
				wantSuccess = 2
			}
			h.spaceMu.Lock()
			for _, sid := range ids {
				seedReadySession(h.spaceRuntimeLocked(spaceRunKey(sp.ID, sid)), "bot-lead")
			}
			h.spaceMu.Unlock()
			calls, _ := lifecycleSidecar(t, h, nil)
			start := make(chan struct{})
			results := make(chan error, len(ids))
			for _, sid := range ids {
				go func() {
					<-start
					results <- api.DeleteSpaceSession(sp.ID, sid)
				}()
			}
			close(start)
			success := 0
			for range ids {
				if err := <-results; err == nil {
					success++
				}
			}
			if success != wantSuccess {
				t.Fatalf("successful deletes = %d, want %d", success, wantSuccess)
			}
			fresh := assertSpaceReplacement(t, h.spaces, sp.ID, ids...)
			if sessions := h.spaces.sessionsOf(sp.ID); len(sessions) != 1 {
				t.Fatalf("remaining sessions = %d", len(sessions))
			}
			closed := map[string]bool{}
			for range wantSuccess {
				select {
				case call := <-calls:
					var params struct{ Key string }
					if err := json.Unmarshal(call.Params, &params); err != nil {
						t.Fatal(err)
					}
					if call.Method != "close" || closed[params.Key] ||
						(params.Key != spaceSessionKey(sp.ID, ids[0], "bot-lead") && params.Key != spaceSessionKey(sp.ID, ids[1], "bot-lead")) {
						t.Fatalf("unexpected or duplicate close: %s %s", call.Method, params.Key)
					}
					closed[params.Key] = true
				default:
					t.Fatal("missing close call")
				}
			}
			h.spaceMu.Lock()
			remaining := len(h.spaceRuntimes)
			rt := h.spaceRuntimeLocked(spaceRunKey(sp.ID, fresh.ID))
			sess := seedReadySession(rt, "bot-lead")
			h.spaceMu.Unlock()
			if remaining != 0 {
				t.Fatalf("deleted runtimes retained: %d", remaining)
			}
			for _, sid := range ids {
				if err := api.DeleteSpaceSession(sp.ID, sid); err == nil {
					t.Fatal("duplicate deletion succeeded")
				}
			}
			h.spaceMu.Lock()
			intact := h.spaceRuntimes[spaceRunKey(sp.ID, fresh.ID)] == rt && !rt.closing && rt.cancelGen == 0 && rt.sessions["bot-lead"] == sess
			h.spaceMu.Unlock()
			if !intact || len(calls) != 0 || assertSpaceReplacement(t, h.spaces, sp.ID, ids...).ID != fresh.ID {
				t.Fatal("duplicate deletion disturbed replacement")
			}
		})
	}
}

func TestSpaceLifecycleArchiveDuringDeleteCreatesOneReplacement(t *testing.T) {
	for _, sameSession := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-session=%t", sameSession), func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp := lifecycleSpace(t, api, false)
			deletedID, archivedID := sp.ActiveSessionID, sp.ActiveSessionID
			if !sameSession {
				second, err := api.NewSpaceSession(sp.ID, "my-second-session")
				if err != nil {
					t.Fatal(err)
				}
				archivedID = second.ID
			}
			h.spaceMu.Lock()
			seedReadySession(h.spaceRuntimeLocked(spaceRunKey(sp.ID, deletedID)), "bot-lead")
			h.spaceMu.Unlock()
			calls, respond := lifecycleSidecar(t, h, map[string]bool{"close": true})
			deleted := make(chan error, 1)
			go func() { deleted <- api.DeleteSpaceSession(sp.ID, deletedID) }()
			closeCall := lifecycleCall(t, calls, "close", spaceSessionKey(sp.ID, deletedID, "bot-lead"))
			defer respond(closeCall)
			if err := api.ArchiveSpaceSession(sp.ID, archivedID, true); err != nil {
				t.Fatal(err)
			}
			respond(closeCall)
			select {
			case err := <-deleted:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("delete did not finish after concurrent archive")
			}
			fresh := assertSpaceReplacement(t, h.spaces, sp.ID, deletedID, archivedID)
			wantSessions := 2
			if sameSession {
				wantSessions = 1
			}
			h.spaces.flush()
			reopened, err := openSpaceStore(h.opts.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(reopened.flush)
			t.Cleanup(reopened.closeAllRepos)
			if got := assertSpaceReplacement(t, reopened, sp.ID, deletedID, archivedID); got != fresh {
				t.Fatalf("replacement changed after reload: %+v, want %+v", got, fresh)
			}
			if sessions := reopened.sessionsOf(sp.ID); len(sessions) != wantSessions || reopened.hasSession(sp.ID, deletedID) {
				t.Fatalf("wrong persisted sessions: %+v", sessions)
			}
			if !sameSession && !reopened.hasSession(sp.ID, archivedID) {
				t.Fatal("concurrent archive was lost")
			}
		})
	}
}

func TestSpaceLifecycleConcurrentArchivesCreateOneReplacement(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := lifecycleSpace(t, api, false)
	second, err := api.NewSpaceSession(sp.ID, "my-second-session")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, sid := range []string{sp.ActiveSessionID, second.ID} {
		go func() {
			<-start
			results <- api.ArchiveSpaceSession(sp.ID, sid, true)
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	fresh := assertSpaceReplacement(t, h.spaces, sp.ID, sp.ActiveSessionID, second.ID)
	if sessions := h.spaces.sessionsOf(sp.ID); len(sessions) != 3 {
		t.Fatalf("archived sessions lost or duplicate replacements created: %+v", sessions)
	}
	if err := api.ArchiveSpaceSession(sp.ID, sp.ActiveSessionID, true); err != nil {
		t.Fatal(err)
	}
	if got := assertSpaceReplacement(t, h.spaces, sp.ID, sp.ActiveSessionID, second.ID); got != fresh {
		t.Fatal("duplicate archive replaced the fresh session")
	}
}

func TestSpaceLifecycleCancelledBatchSettlesExactlyOnce(t *testing.T) {
	for _, global := range []bool{false, true} {
		t.Run(fmt.Sprintf("global=%t", global), func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp := lifecycleSpace(t, api, false)
			sid := sp.ActiveSessionID
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(spaceRunKey(sp.ID, sid))
			seedReadySession(rt, "bot-lead")
			batch := &spaceDispatchBatch{id: "my-batch", results: map[string]*spaceDispatchResult{}, order: []string{"run-fe", "run-qa"}}
			for _, item := range []struct{ botID, runID string }{{"bot-fe", "run-fe"}, {"bot-qa", "run-qa"}} {
				sess := seedReadySession(rt, item.botID)
				sess.status = "running"
				sess.activeRun = &spaceRun{
					runID: item.runID, spaceID: sp.ID, sessionID: sid, botID: item.botID, botName: item.botID,
					source: "dispatch", batchID: batch.id, startedAt: now() - 1000,
					handoffs: map[string]*spaceHandoff{"bot-lead": {targetID: "bot-lead", reason: "must not hand off"}},
				}
				sess.activeRun.textBuf.WriteString("my-output")
				batch.results[item.runID] = &spaceDispatchResult{botID: item.botID, botName: item.botID, task: "my-task"}
			}
			rt.batches[batch.id] = batch
			h.spaceMu.Unlock()
			calls := captureSpacePrompts(t, h)
			var err error
			if global {
				err = api.CancelSpaceSession(context.Background(), sp.ID, sid)
			} else {
				err = api.CancelSpaceBot(context.Background(), sp.ID, sid, "bot-fe")
			}
			if err != nil {
				t.Fatal(err)
			}
			cancelCalls := 1
			if global {
				cancelCalls = 2
			}
			for range cancelCalls {
				waitSpacePrompt(t, calls)
			}
			h.finishSpaceRun(sp.ID, sid, "bot-fe", Event{"stopReason": "cancelled"})
			h.finishSpaceRun(sp.ID, sid, "bot-fe", Event{"stopReason": "cancelled"})
			h.completeBatchWorker(sp.ID, sid, batch.id, "run-fe", "duplicate", "duplicate")
			h.spaceMu.Lock()
			result := *batch.results["run-fe"]
			h.spaceMu.Unlock()
			if !global && (!result.done || result.errMsg != "已取消" || result.output != "my-output") {
				t.Fatalf("cancelled result not terminal/idempotent: %+v", result)
			}
			if len(calls) != 0 {
				t.Fatal("worker cancellation launched a handoff or premature summary")
			}
			h.finishSpaceRun(sp.ID, sid, "bot-qa", Event{"stopReason": "end_turn"})
			var wg sync.WaitGroup
			for range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					h.completeBatchWorker(sp.ID, sid, batch.id, "run-qa", "duplicate", "")
				}()
			}
			wg.Wait()
			h.spaceRunWG.Wait()
			h.spaceMu.Lock()
			remaining := len(rt.batches)
			h.spaceMu.Unlock()
			want := 1
			if global {
				want = 0
			}
			if remaining != 0 || len(calls) != want {
				t.Fatalf("remaining batches=%d summary calls=%d, want 0/%d", remaining, len(calls), want)
			}
			if !global {
				params := <-calls
				if params["key"] != spaceSessionKey(sp.ID, sid, "bot-lead") || !strings.Contains(promptTextOf(t, params), "已取消") {
					t.Fatalf("wrong summary: %v", params)
				}
			}
		})
	}
}

func TestSpaceLifecycleStaleProposalRejected(t *testing.T) {
	for _, stale := range []string{"generation", "runtime", "cancelled", "closing"} {
		t.Run(stale, func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp := lifecycleSpace(t, api, true)
			runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
			run := &spaceRun{spaceID: sp.ID, sessionID: sp.ActiveSessionID, botID: "bot-lead", runID: "my-run", isLead: true}
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(runKey)
			switch stale {
			case "generation":
				rt.cancelGen++
			case "runtime":
				delete(h.spaceRuntimes, runKey)
				h.spaceRuntimeLocked(runKey)
			case "cancelled":
				run.cancelled = true
			case "closing":
				rt.closing = true
			}
			h.spaceMu.Unlock()
			if h.proposeSpaceDispatch(rt, run, []SpaceDispatchEntry{{RunID: "my-worker", BotID: "bot-fe", Task: "my-task"}}) {
				t.Fatal("stale callback registered a proposal")
			}
			h.spaceMu.Lock()
			pending := len(h.spaceRuntimes[runKey].pendingDispatches)
			h.spaceMu.Unlock()
			if pending != 0 {
				t.Fatalf("stale proposal retained: %d", pending)
			}
		})
	}
}

func TestSpaceLifecycleWakeApprovalAndDuplicateTiming(t *testing.T) {
	for _, leader := range []bool{false, true} {
		for _, approval := range []bool{false, true} {
			for _, late := range []bool{false, true} {
				t.Run(fmt.Sprintf("leader=%t/approval=%t/late=%t", leader, approval, late), func(t *testing.T) {
					h, api := newTestSpaceHost(t)
					sp := lifecycleSpace(t, api, approval)
					sid := sp.ActiveSessionID
					botID := "bot-lead"
					if !leader {
						botID = "bot-qa"
					}
					run := &spaceRun{runID: "my-run", spaceID: sp.ID, sessionID: sid, botID: botID, botName: "my-actor", isLead: leader, startedAt: now() - 1000}
					run.textBuf.WriteString("my-report")
					if leader && !late {
						run.textBuf.WriteString(` <dispatch>[{"to":"bot-fe","task":"my-structured-task"}]</dispatch>`)
					}
					h.spaceMu.Lock()
					rt := h.spaceRuntimeLocked(spaceRunKey(sp.ID, sid))
					sess := seedReadySession(rt, botID)
					sess.status, sess.activeRun = "running", run
					seedReadySession(rt, "bot-fe")
					h.spaceMu.Unlock()
					calls := captureSpacePrompts(t, h)
					if late {
						h.finishSpaceRun(sp.ID, sid, botID, Event{"stopReason": "end_turn"})
					}
					req := spaceWakeRequest{Key: spaceSessionKey(sp.ID, sid, botID), To: "bot-fe", Reason: "my-wake-task"}
					var wg sync.WaitGroup
					for range 8 {
						wg.Add(1)
						go func() {
							defer wg.Done()
							if res := h.requestSpaceWake(req); !res.OK {
								t.Errorf("wake rejected: %s", res.Error)
							}
						}()
					}
					wg.Wait()
					if !late {
						h.finishSpaceRun(sp.ID, sid, botID, Event{"stopReason": "end_turn"})
					}
					if res := h.requestSpaceWake(req); !res.OK {
						t.Fatal(res.Error)
					}
					h.spaceRunWG.Wait()
					h.spaceMu.Lock()
					pending, wakes, queued := len(rt.pendingDispatches), rt.chainWakes[run.chainID], len(rt.sessions["bot-fe"].queue)
					var proposal *spacePendingDispatch
					for _, pd := range rt.pendingDispatches {
						proposal = pd
					}
					h.spaceMu.Unlock()
					if wakes != 1 || queued != 0 {
						t.Fatalf("duplicate wake: chain count=%d queued=%d", wakes, queued)
					}
					if leader && approval {
						if pending != 1 || len(calls) != 0 || len(proposal.entries) != 1 {
							t.Fatalf("approval bypass/duplicate: pending=%d RPCs=%d", pending, len(calls))
						}
						task := proposal.entries[0].Task
						if !strings.Contains(task, "my-wake-task") || (!late && !strings.Contains(task, "my-structured-task")) {
							t.Fatalf("proposal lost merged task: %s", task)
						}
						if err := h.approveSpaceDispatch(context.Background(), sp.ID, sid, proposal.id, nil); err != nil {
							t.Fatal(err)
						}
						if err := h.approveSpaceDispatch(context.Background(), sp.ID, sid, proposal.id, nil); err == nil {
							t.Fatal("proposal approved twice")
						}
						h.spaceRunWG.Wait()
					} else if pending != 0 {
						t.Fatalf("unexpected proposal: %d", pending)
					}
					if len(calls) != 1 {
						t.Fatalf("prompt count=%d, want 1", len(calls))
					}
					params := <-calls
					if params["key"] != spaceSessionKey(sp.ID, sid, "bot-fe") {
						t.Fatalf("wrong wake target: %v", params)
					}
					if leader && !late && !strings.Contains(promptTextOf(t, params), "my-structured-task") {
						t.Fatal("dispatch task lost from handoff")
					}
				})
			}
		}
	}
}
