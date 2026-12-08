package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antdv-next/x-chat/internal/sidecar"
)

func waitSpacePrompt(t *testing.T, prompts <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case params := <-prompts:
		return params
	case <-time.After(2 * time.Second):
		t.Fatal("space_wake did not wake the target")
		return nil
	}
}

func promptTextOf(t *testing.T, params map[string]any) string {
	t.Helper()
	blocks, _ := params["blocks"].([]any)
	if len(blocks) == 0 {
		t.Fatal("prompt has no blocks")
	}
	first, _ := blocks[0].(map[string]any)
	text, _ := first["text"].(string)
	return text
}

func seedReadySession(rt *spaceRuntime, botID string) *spaceMemberSession {
	sess := &spaceMemberSession{
		botID:        botID,
		status:       "ready",
		acpSessionID: "acp-" + botID,
		pending:      map[string]bool{},
	}
	rt.sessions[botID] = sess
	return sess
}

func newWakeTestSpace(t *testing.T, h *Host, api *API, leaderMode string) Space {
	t.Helper()
	in := SpaceInput{
		Name:         "space_wake 测试",
		LeaderMode:   leaderMode,
		MemberBotIDs: []string{"bot-fe"},
	}
	if leaderMode == "agent" {
		in.LeaderName = "超管"
		in.LeaderAgentID = "claude-code"
		in.MemberBotIDs = []string{"bot-fe", "bot-qa"}
	} else {
		in.MemberBotIDs = []string{"bot-lead", "bot-fe"}
		in.LeadBotID = "bot-lead"
	}
	sp, err := api.CreateSpace(in)
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	return sp
}

func TestResolveSpaceWakeTarget(t *testing.T) {
	h, _ := newTestSpaceHost(t)

	dedicated := Space{
		ID:            "sp-dedicated",
		LeaderMode:    "agent",
		LeaderName:    "超管",
		LeaderAgentID: "claude-code",
		MemberBotIDs:  []string{"bot-fe", "bot-qa"},
	}
	for _, tc := range []struct {
		to   string
		want string
		ok   bool
	}{
		{"超管", spaceLeaderBotID, true},
		{"__leader__", spaceLeaderBotID, true},
		{"bot-fe", "bot-fe", true},
		{"前端", "bot-fe", true},
		{"bot-qa", "bot-qa", true},
		{"nobody", "", false},
		{"", "", false},
	} {
		got, ok := h.resolveSpaceWakeTarget(dedicated, tc.to)
		if ok != tc.ok || got.ID != tc.want {
			t.Fatalf("resolveSpaceWakeTarget(%q) = %q,%v want %q,%v", tc.to, got.ID, ok, tc.want, tc.ok)
		}
	}

	botLed := Space{
		ID:           "sp-bot-led",
		LeaderMode:   "bot",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	for _, tc := range []struct {
		to   string
		want string
		ok   bool
	}{
		{"架构师", "bot-lead", true},
		{"bot-lead", "bot-lead", true},
		{"前端", "bot-fe", true},
		{"超管", "", false},
	} {
		got, ok := h.resolveSpaceWakeTarget(botLed, tc.to)
		if ok != tc.ok || got.ID != tc.want {
			t.Fatalf("resolveSpaceWakeTarget(%q) = %q,%v want %q,%v", tc.to, got.ID, ok, tc.want, tc.ok)
		}
	}
}

func TestSpaceWakeGuidance(t *testing.T) {
	sp := Space{ID: "sp-1", Name: "研发群", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead", "bot-fe"}}
	bot := Bot{ID: "bot-fe", Name: "前端"}
	sf := SpaceFiles{MemoryPath: "/tmp/spaces/sp-1/MEMORY.md"}
	bf := BotFiles{MemoryPath: "/tmp/bots/bot-fe/MEMORY.md"}

	memberRules := spaceRulesText(sp, sf, bf, false, false)
	if !strings.Contains(memberRules, "space_wake") || !strings.Contains(memberRules, "不会唤醒") {
		t.Fatalf("member rules missing space_wake guidance:\n%s", memberRules)
	}
	if strings.Contains(memberRules, "@<Leader名称>") {
		t.Fatalf("member rules still teach text mentions:\n%s", memberRules)
	}
	leaderRules := spaceRulesText(sp, sf, bf, true, false)
	if !strings.Contains(leaderRules, "space_wake") {
		t.Fatalf("leader rules missing space_wake guidance:\n%s", leaderRules)
	}

	hashes := computeSpacePromptHashes(sp, sf, bf, false, false)
	prompt := buildSpaceMemberPrompt(sp, bot, sf, bf, SpaceMemberState{}, hashes, true, "", "handoff", "请处理汇报")
	if !strings.Contains(prompt, "有人（超管或其他成员）通过 space_wake") {
		t.Fatalf("member handoff prompt missing peer guidance:\n%s", prompt)
	}
	leadPrompt := buildSpaceMemberPrompt(sp, Bot{ID: "bot-lead", Name: "架构师"}, sf, bf, SpaceMemberState{}, hashes, true, "", "handoff", "请处理汇报")
	if !strings.Contains(leadPrompt, "成员通过 space_wake") || !strings.Contains(leadPrompt, "非必要不要重新派发") {
		t.Fatalf("leader handoff prompt missing guidance:\n%s", leadPrompt)
	}
}

func TestSpaceWakeHandoffAtTurnEnd(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		hop:       0,
		chainID:   "chain-1",
		cancelGen: 0,
		startedAt: now(),
	}
	run.textBuf.WriteString("组件抽离完成，请决定旧结论是否作废。")

	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, spaceLeaderBotID)
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	res := h.requestSpaceWake(spaceWakeRequest{
		Key:    spaceSessionKey(sp.ID, sessionID, "bot-fe"),
		To:     "超管",
		Reason: "请决定旧结论是否作废",
	})
	if !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}

	// Explicit tool calls must survive a truncated/errored turn.
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{
		"type": "turn_end", "stopReason": "max_tokens", "error": "output limit",
	})

	params := waitSpacePrompt(t, prompts)
	if got, _ := params["key"].(string); got != spaceSessionKey(sp.ID, sessionID, spaceLeaderBotID) {
		t.Fatalf("prompt target = %q, want Leader", got)
	}
	prompt := promptTextOf(t, params)
	for _, want := range []string{"space_wake", "请决定旧结论是否作废", "组件抽离完成", "output limit"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("Leader prompt missing %q:\n%s", want, prompt)
		}
	}

	found := false
	for _, ev := range h.spaces.transcript(runKey) {
		if ev["type"] == "bot_run_start" && ev["source"] == "handoff" {
			found = true
			if ev["dispatchedBy"] != "前端" {
				t.Fatalf("handoff run missing dispatchedBy: %+v", ev)
			}
		}
	}
	if !found {
		t.Fatal("handoff bot_run_start not recorded")
	}
}

func TestSpaceWakeHandoffBotLeader(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "bot")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
	}
	run.textBuf.WriteString("请架构师接手")
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, "bot-lead")
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	res := h.requestSpaceWake(spaceWakeRequest{
		Key:    spaceSessionKey(sp.ID, sessionID, "bot-fe"),
		To:     "bot-lead",
		Reason: "请接手验收",
	})
	if !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "end_turn"})

	params := waitSpacePrompt(t, prompts)
	if got, _ := params["key"].(string); got != spaceSessionKey(sp.ID, sessionID, "bot-lead") {
		t.Fatalf("prompt target = %q, want bot-lead", got)
	}
	if prompt := promptTextOf(t, params); !strings.Contains(prompt, "请接手验收") {
		t.Fatalf("bot-leader prompt missing reason:\n%s", prompt)
	}
}

func TestSpaceWakeHandoffToPeerMember(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
	}
	run.textBuf.WriteString("请测试接手回归")
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, "bot-qa")
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	res := h.requestSpaceWake(spaceWakeRequest{
		Key:    spaceSessionKey(sp.ID, sessionID, "bot-fe"),
		To:     "bot-qa",
		Reason: "请做回归验收",
	})
	if !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "end_turn"})

	params := waitSpacePrompt(t, prompts)
	if got, _ := params["key"].(string); got != spaceSessionKey(sp.ID, sessionID, "bot-qa") {
		t.Fatalf("prompt target = %q, want bot-qa", got)
	}
	if prompt := promptTextOf(t, params); !strings.Contains(prompt, "有人（超管或其他成员）通过 space_wake") {
		t.Fatalf("peer prompt missing handoff guidance:\n%s", prompt)
	}
}

func TestSpaceWakeLateToolCall(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	run.textBuf.WriteString("工具调用迟到了")
	run.endErr = "output limit"
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "ready", acpSessionID: "acp-fe", pending: map[string]bool{}, lastRun: run,
	}
	seedReadySession(rt, spaceLeaderBotID)
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	for range 2 {
		res := h.requestSpaceWake(spaceWakeRequest{
			Key:    spaceSessionKey(sp.ID, sessionID, "bot-fe"),
			To:     "超管",
			Reason: "请接手",
		})
		if !res.OK {
			t.Fatalf("late space_wake rejected: %+v", res)
		}
	}
	params := waitSpacePrompt(t, prompts)
	if prompt := promptTextOf(t, params); !strings.Contains(prompt, "工具调用迟到了") ||
		!strings.Contains(prompt, "（本回合异常结束：output limit）") {
		t.Fatalf("late handoff prompt missing report/error:\n%s", prompt)
	}
	select {
	case extra := <-prompts:
		t.Fatalf("duplicate space_wake produced a second wake: %+v", extra)
	default:
	}
}

func TestSpaceWakeGuards(t *testing.T) {
	for _, tc := range []struct {
		name        string
		to          string
		batchID     string
		hop         int
		runGen      int
		runtimeGen  int
		chainWakes  int
		wantErrPart string
	}{
		{name: "unknown target", to: "nobody", wantErrPart: "不是本空间"},
		{name: "self wake", to: "bot-fe", wantErrPart: "不能唤醒自己"},
		{name: "batch worker", to: "超管", batchID: "batch-1", wantErrPart: "批量派发"},
		{name: "hop limit", to: "超管", hop: maxSpaceHops, wantErrPart: "调度上限"},
		{name: "stale generation", to: "超管", runGen: 0, runtimeGen: 1, wantErrPart: "已被取消"},
		{name: "chain budget", to: "超管", chainWakes: maxSpaceChainWakes, wantErrPart: "移交次数"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp := newWakeTestSpace(t, h, api, "agent")
			sessionID := sp.ActiveSessionID
			runKey := spaceRunKey(sp.ID, sessionID)
			run := &spaceRun{
				runID:     "run-worker",
				spaceID:   sp.ID,
				sessionID: sessionID,
				botID:     "bot-fe",
				botName:   "前端",
				source:    "mention",
				hop:       tc.hop,
				chainID:   "chain-1",
				batchID:   tc.batchID,
				cancelGen: tc.runGen,
				startedAt: now(),
				handoffs:  map[string]*spaceHandoff{},
			}
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(runKey)
			rt.cancelGen = tc.runtimeGen
			rt.chainWakes["chain-1"] = tc.chainWakes
			rt.sessions["bot-fe"] = &spaceMemberSession{
				botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
			}
			h.spaceMu.Unlock()

			res := h.requestSpaceWake(spaceWakeRequest{
				Key:    spaceSessionKey(sp.ID, sessionID, "bot-fe"),
				To:     tc.to,
				Reason: "请接手",
			})
			if res.OK {
				t.Fatalf("space_wake unexpectedly accepted: %+v", res)
			}
			if !strings.Contains(res.Error, tc.wantErrPart) {
				t.Fatalf("error = %q, want contains %q", res.Error, tc.wantErrPart)
			}
		})
	}
}

func TestSpaceWakeCancelledRunSkipsHandoff(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, spaceLeaderBotID)
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	if res := h.requestSpaceWake(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, "bot-fe"), To: "超管", Reason: "请接手",
	}); !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "cancelled"})
	h.spaceRunWG.Wait()
	select {
	case params := <-prompts:
		t.Fatalf("cancelled run still woke the Leader: %+v", params)
	default:
	}
}

func TestInvokeSpaceBotStaleDropPumpsNextQueued(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	blocking := &spaceRun{runID: "run-blocking", botID: spaceLeaderBotID}
	rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
		botID: spaceLeaderBotID, status: "running", acpSessionID: "acp-leader",
		pending: map[string]bool{}, activeRun: blocking,
	}
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)

	// First request is queued under generation 0, then the space is cancelled.
	h.invokeSpaceBot(context.Background(), sp.ID, sessionID, spaceLeaderBotID, "run-stale", "handoff", "stale", nil, 1, "", "", 0, 0, "chain-1")
	h.spaceMu.Lock()
	rt.cancelGen = 1
	h.spaceMu.Unlock()
	// The second request belongs to the new generation and must still run.
	h.invokeSpaceBot(context.Background(), sp.ID, sessionID, spaceLeaderBotID, "run-valid", "handoff", "valid", nil, 1, "", "", 0, 1, "chain-1")
	h.spaceMu.Lock()
	blockingSess := rt.sessions[spaceLeaderBotID]
	blockingSess.activeRun = nil
	blockingSess.status = "ready"
	h.spaceMu.Unlock()

	h.pumpSpaceQueue(sp.ID, sessionID, spaceLeaderBotID)
	h.spaceRunWG.Wait()

	params := waitSpacePrompt(t, prompts)
	if prompt := promptTextOf(t, params); !strings.Contains(prompt, "valid") {
		t.Fatalf("valid queued request was not started after stale drop:\n%s", prompt)
	}
	select {
	case extra := <-prompts:
		t.Fatalf("unexpected extra prompt: %+v", extra)
	default:
	}
	h.spaceMu.Lock()
	queueLen := len(rt.sessions[spaceLeaderBotID].queue)
	h.spaceMu.Unlock()
	if queueLen != 0 {
		t.Fatalf("queue not drained: %d", queueLen)
	}
}

func TestOnSidecarCallRoutesSpaceWake(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID: "run-worker", spaceID: sp.ID, sessionID: sessionID,
		botID: "bot-fe", botName: "前端", chainID: "chain-1", startedAt: now(),
		handoffs: map[string]*spaceHandoff{},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	h.spaceMu.Unlock()

	params, _ := json.Marshal(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, "bot-fe"), To: "超管", Reason: "请接手",
	})
	out, err := h.onSidecarCall("space_wake", params)
	if err != nil {
		t.Fatalf("onSidecarCall: %v", err)
	}
	res, ok := out.(spaceWakeResult)
	if !ok || !res.OK {
		t.Fatalf("unexpected result: %#v", out)
	}
	if _, err := h.onSidecarCall("unknown", nil); err == nil {
		t.Fatal("unknown sidecar method should fail")
	}
}

// TestSpaceMcpShim exercises the bundled `--space-mcp` mode over stdio: the
// agent-facing half of the tool is real JSON-RPC, not a text convention.
func TestSpaceMcpShim(t *testing.T) {
	script := sidecar.Script()
	if len(script) == 0 {
		t.Skip("sidecar bundle not built; run pnpm build:sidecar")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available")
	}

	type captured struct {
		Key    string `json:"key"`
		To     string `json:"to"`
		Reason string `json:"reason"`
	}
	var got captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_ = json.NewEncoder(w).Encode(spaceWakeResult{OK: true, Queued: true, Message: "已受理"})
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "sidecar.mjs")
	if err := os.WriteFile(path, script, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", path, "--space-mcp")
	cmd.Env = append(os.Environ(),
		"XCHAT_MCP_URL="+srv.URL+"/space-wake",
		"XCHAT_MCP_TOKEN=test-token",
		"XCHAT_SPACE_KEY=space:sp-1:sess-1:bot-fe",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	reader := bufio.NewReader(stdout)
	roundTrip := func(id any, method string, params any) map[string]any {
		req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := stdin.Write(append(req, '\n')); err != nil {
			t.Fatal(err)
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read %s response: %v", method, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("bad %s response %q: %v", method, line, err)
		}
		return out
	}

	init := roundTrip(1, "initialize", map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}})
	if init["result"] == nil {
		t.Fatalf("initialize failed: %+v", init)
	}
	list := roundTrip(2, "tools/list", map[string]any{})
	result, _ := list["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools/list = %+v, want one space_wake tool", list)
	}
	tool, _ := tools[0].(map[string]any)
	if tool["name"] != spaceWakeTool {
		t.Fatalf("tool name = %v, want %s", tool["name"], spaceWakeTool)
	}

	call := roundTrip(3, "tools/call", map[string]any{
		"name": spaceWakeTool,
		"arguments": map[string]any{
			"to": "bot-qa", "reason": "请验收",
		},
	})
	if call["error"] != nil {
		t.Fatalf("tools/call failed: %+v", call)
	}
	if got.Key != "space:sp-1:sess-1:bot-fe" || got.To != "bot-qa" || got.Reason != "请验收" {
		t.Fatalf("bridge received %+v", got)
	}
	callResult, _ := call["result"].(map[string]any)
	if callResult["isError"] == true {
		t.Fatalf("tool reported an error: %+v", call)
	}

	// JSON-RPC 2.0 / MCP clients may also use string request IDs.
	strPing := roundTrip("req-str-1", "ping", map[string]any{})
	if strPing["id"] != "req-str-1" || strPing["error"] != nil {
		t.Fatalf("string-id ping failed: %+v", strPing)
	}
}

func TestResolveSpaceWakeTargetStripsLeadingAt(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")

	if got, ok := h.resolveSpaceWakeTarget(sp, "@bot-qa"); !ok || got.ID != "bot-qa" {
		t.Fatalf("resolve @bot-qa = (%+v, %v), want bot-qa", got, ok)
	}
	if got, ok := h.resolveSpaceWakeTarget(sp, " @超管 "); !ok || got.ID != spaceLeaderBotID {
		t.Fatalf("resolve @超管 = (%+v, %v), want %s", got, ok, spaceLeaderBotID)
	}
	if _, ok := h.resolveSpaceWakeTarget(sp, "@"); ok {
		t.Fatalf("bare @ should not resolve")
	}
}

func TestSpaceWakeLateCallRejectedAfterSingleBotCancel(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, spaceLeaderBotID)
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "cancelled"})

	res := h.requestSpaceWake(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, "bot-fe"), To: "超管", Reason: "迟到的移交",
	})
	if res.OK {
		t.Fatalf("late space_wake after single-bot cancel should be rejected: %+v", res)
	}
	h.spaceRunWG.Wait()
	select {
	case params := <-prompts:
		t.Fatalf("cancelled run woke target via late call: %+v", params)
	default:
	}
}

func TestSpaceCancelledRunPumpsQueuedFollowUp(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", acpSessionID: "acp-bot-fe", pending: map[string]bool{}, activeRun: run,
		queue: []*spaceInvoke{
			{
				spaceID: sp.ID, sessionID: sessionID, botID: "bot-fe", runID: "run-next",
				source: "mention", instruction: "新任务", expectedCancelGen: currentSpaceCancelGen, chainID: "chain-2",
			},
		},
	}
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "cancelled"})

	select {
	case params := <-prompts:
		if params["key"] != spaceSessionKey(sp.ID, sessionID, "bot-fe") {
			t.Fatalf("unexpected prompt key: %v", params["key"])
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("queued follow-up was not pumped after cancelled run")
	}
	h.spaceRunWG.Wait()
}

func TestLeadSpaceWakeDeduplicatesSameTargetDispatch(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	run := &spaceRun{
		runID:     "run-lead",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     spaceLeaderBotID,
		botName:   "超管",
		isLead:    true,
		source:    "lead",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	run.textBuf.WriteString("交给你处理\n<dispatch>[{\"to\": \"bot-fe\", \"task\": \"修按钮\"}]</dispatch>")
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
		botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, "bot-fe")
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	if res := h.requestSpaceWake(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, spaceLeaderBotID), To: "bot-fe", Reason: "修按钮",
	}); !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}
	h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})

	var params map[string]any
	select {
	case params = <-prompts:
		if params["key"] != spaceSessionKey(sp.ID, sessionID, "bot-fe") {
			t.Fatalf("unexpected prompt key: %v", params["key"])
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("bot-fe was not woken")
	}
	h.spaceRunWG.Wait()

	// The dispatch was folded into the handoff, so its task text must survive.
	if prompt := promptTextOf(t, params); !strings.Contains(prompt, "修按钮") {
		t.Fatalf("handoff prompt dropped the dispatch task:\n%s", prompt)
	}

	h.spaceMu.Lock()
	queued := len(rt.sessions["bot-fe"].queue)
	batches := len(rt.batches)
	h.spaceMu.Unlock()
	if queued != 0 || batches != 0 {
		t.Fatalf("duplicate dispatch leaked: queued=%d batches=%d", queued, batches)
	}
}

// TestSidecarPassesSpaceMcpServer checks the ACP wiring: a space session
// receives the x-chat-space MCP server (stdio shim + loopback bridge).
func TestSidecarPassesSpaceMcpServer(t *testing.T) {
	script := sidecar.Script()
	if len(script) == 0 {
		t.Skip("sidecar bundle not built; run pnpm build:sidecar")
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	dir := t.TempDir()
	sidecarPath := filepath.Join(dir, "sidecar.mjs")
	if err := os.WriteFile(sidecarPath, script, 0o644); err != nil {
		t.Fatal(err)
	}
	fakePath := filepath.Join(dir, "fake-agent.mjs")
	recordPath := filepath.Join(dir, "session-new.json")
	fake := `
import { createInterface } from "node:readline";
import { writeFileSync } from "node:fs";
const send = (frame) => process.stdout.write(JSON.stringify(frame) + "\n");
const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
lines.on("line", (line) => {
  if (!line.trim()) return;
  const msg = JSON.parse(line);
  if (msg.id === undefined) return;
  if (msg.method === "initialize") {
    send({ jsonrpc: "2.0", id: msg.id, result: { protocolVersion: 1, agentCapabilities: {}, authMethods: [] } });
    return;
  }
  if (msg.method === "session/new") {
    writeFileSync(process.env.FAKE_RECORD, JSON.stringify({ ...msg.params, processCwd: process.cwd() }));
    send({ jsonrpc: "2.0", id: msg.id, result: { sessionId: "fake-session" } });
    return;
  }
  send({ jsonrpc: "2.0", id: msg.id, result: {} });
});
`
	if err := os.WriteFile(fakePath, []byte(fake), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(nodePath, sidecarPath)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 1<<20), 8<<20)
	readFrame := func() map[string]any {
		t.Helper()
		if !scanner.Scan() {
			t.Fatalf("sidecar closed: %v", scanner.Err())
		}
		var f map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
			t.Fatalf("bad sidecar frame %q: %v", scanner.Text(), err)
		}
		return f
	}
	for {
		if f := readFrame(); f["method"] == "ready" {
			break
		}
	}
	open, _ := json.Marshal(map[string]any{
		"id": 1, "method": "open",
		"params": map[string]any{
			"key": "space:sp-1:sess-1:bot-fe",
			"agent": map[string]any{
				"id": "fake", "command": nodePath, "args": []string{fakePath},
				"env": map[string]string{"FAKE_RECORD": recordPath},
			},
			"cwd": ".",
		},
	})
	if _, err := stdin.Write(append(open, '\n')); err != nil {
		t.Fatal(err)
	}
	for {
		f := readFrame()
		if f["id"] == float64(1) {
			if f["error"] != nil {
				t.Fatalf("open failed: %+v", f)
			}
			break
		}
	}
	var params struct {
		Cwd        string `json:"cwd"`
		ProcessCwd string `json:"processCwd"`
		MCPServers []struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		} `json:"mcpServers"`
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		b, err := os.ReadFile(recordPath)
		if err == nil {
			if err := json.Unmarshal(b, &params); err != nil {
				t.Fatalf("bad session/new params: %v", err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake agent never recorded session/new: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	wantCwd, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{params.Cwd, params.ProcessCwd} {
		realCwd, err := filepath.EvalSymlinks(cwd)
		if !filepath.IsAbs(cwd) || err != nil || realCwd != wantCwd {
			t.Errorf("agent cwd = %q (resolved %q, %v), want absolute %q", cwd, realCwd, err, wantCwd)
		}
	}
	if len(params.MCPServers) != 1 {
		t.Fatalf("mcpServers = %+v, want one space server", params.MCPServers)
	}
	srv := params.MCPServers[0]
	wantNode, _ := filepath.EvalSymlinks(nodePath)
	gotNode, _ := filepath.EvalSymlinks(srv.Command)
	if srv.Name != "x-chat-space" || gotNode != wantNode {
		t.Fatalf("mcp server = %+v", srv)
	}
	if len(srv.Args) != 2 || srv.Args[0] != sidecarPath || srv.Args[1] != "--space-mcp" {
		t.Fatalf("mcp args = %v", srv.Args)
	}
	env := map[string]string{}
	for _, e := range srv.Env {
		env[e.Name] = e.Value
	}
	if env["XCHAT_SPACE_KEY"] != "space:sp-1:sess-1:bot-fe" || env["XCHAT_MCP_URL"] == "" || env["XCHAT_MCP_TOKEN"] == "" {
		t.Fatalf("mcp env = %+v", srv.Env)
	}

	// The loopback bridge must bind its token to one session key: a valid
	// token may post its own key, but not another member's.
	post := func(token, key string) (int, map[string]any, error) {
		body, _ := json.Marshal(map[string]any{"key": key, "to": "bot-qa", "reason": "验收"})
		req, err := http.NewRequest("POST", env["XCHAT_MCP_URL"], strings.NewReader(string(body)))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("content-type", "application/json")
		if token != "" {
			req.Header.Set("authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out, nil
	}

	type bridgeReply struct {
		status int
		body   map[string]any
		err    error
	}
	valid := make(chan bridgeReply, 1)
	go func() {
		status, body, err := post(env["XCHAT_MCP_TOKEN"], env["XCHAT_SPACE_KEY"])
		valid <- bridgeReply{status: status, body: body, err: err}
	}()

	// Take over stdout to answer the host call the bridge makes.
	frames := make(chan map[string]any, 8)
	go func() {
		for scanner.Scan() {
			var f map[string]any
			if json.Unmarshal(scanner.Bytes(), &f) == nil {
				frames <- f
			}
		}
		close(frames)
	}()
	var hostCall map[string]any
	timeout := time.After(2 * time.Second)
	for hostCall == nil {
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatal("sidecar closed before calling the host")
			}
			if f["method"] == spaceWakeTool {
				hostCall = f
			}
		case <-timeout:
			t.Fatal("bridge did not forward its own session key to the host")
		}
	}
	var called struct {
		Key    string `json:"key"`
		To     string `json:"to"`
		Reason string `json:"reason"`
	}
	rawParams, _ := json.Marshal(hostCall["params"])
	if err := json.Unmarshal(rawParams, &called); err != nil {
		t.Fatalf("bad host call params: %v", err)
	}
	if called.Key != env["XCHAT_SPACE_KEY"] || called.To != "bot-qa" {
		t.Fatalf("bridge forwarded %+v", called)
	}
	answer, _ := json.Marshal(map[string]any{
		"id":     hostCall["id"],
		"result": spaceWakeResult{OK: true, Message: "已移交"},
	})
	if _, err := stdin.Write(append(answer, '\n')); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-valid:
		if r.err != nil || r.status != 200 || r.body["ok"] != true {
			t.Fatalf("valid bridge call failed: status=%d body=%+v err=%v", r.status, r.body, r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge call did not return")
	}

	if status, body, err := post(env["XCHAT_MCP_TOKEN"], "space:sp-1:sess-1:bot-qa"); err != nil || status != 403 || body["ok"] != false {
		t.Fatalf("cross-key bridge call not rejected: status=%d body=%+v err=%v", status, body, err)
	}
	if status, _, err := post("bad-token", env["XCHAT_SPACE_KEY"]); err != nil || status != 401 {
		t.Fatalf("bad token not rejected: status=%d err=%v", status, err)
	}
}

func TestSpaceWakeRetryStaysIdempotentAfterQueueFills(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs: map[string]*spaceHandoff{
			"bot-qa": {targetID: "bot-qa", targetName: "测试", reason: "请验收"},
		},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	// The target's queue filled up after the first wake was accepted.
	rt.sessions["bot-qa"] = &spaceMemberSession{
		botID: "bot-qa", status: "running", pending: map[string]bool{},
		activeRun: &spaceRun{runID: "run-busy"},
		queue:     make([]*spaceInvoke, maxSpaceQueue),
	}
	h.spaceMu.Unlock()

	res := h.requestSpaceWake(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, "bot-fe"), To: "bot-qa", Reason: "请再看一次",
	})
	if !res.OK {
		t.Fatalf("retry of an accepted wake must stay idempotent: %+v", res)
	}
	h.spaceMu.Lock()
	reason := run.handoffs["bot-qa"].reason
	h.spaceMu.Unlock()
	if !strings.Contains(reason, "请验收") || !strings.Contains(reason, "请再看一次") {
		t.Fatalf("retry reason not merged: %q", reason)
	}
}

func TestSpaceSessionClosedDropsPendingHandoffs(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	run := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		startedAt: now(),
		handoffs: map[string]*spaceHandoff{
			"bot-qa": {targetID: "bot-qa", targetName: "测试", reason: "接手"},
		},
	}
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID: "bot-fe", status: "running", pending: map[string]bool{}, activeRun: run,
	}
	h.spaceMu.Unlock()

	h.spaceSessionClosed(sp.ID, sessionID, "bot-fe", "agent crashed")
	h.spaceRunWG.Wait()

	h.spaceMu.Lock()
	cancelled := run.cancelled
	sent := run.handoffs["bot-qa"].sent
	h.spaceMu.Unlock()
	if !cancelled || !sent {
		t.Fatalf("pending handoff not retired: cancelled=%v sent=%v", cancelled, sent)
	}
	found := false
	for _, ev := range h.spaces.transcript(runKey) {
		text, _ := ev["text"].(string)
		if ev["type"] == "notice" && strings.Contains(text, "space_wake 移交未执行") {
			found = true
		}
	}
	if !found {
		t.Fatal("session close did not surface the dropped handoff")
	}
}

func TestLeadSpaceWakePreservesDispatchDiagnostics(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	run := &spaceRun{
		runID:     "run-lead",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     spaceLeaderBotID,
		botName:   "超管",
		isLead:    true,
		source:    "lead",
		chainID:   "chain-1",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	run.textBuf.WriteString("交给你处理\n<dispatch>[{\"to\": \"bot-fe\", \"task\": \"修按钮\"}, {\"to\": \"ghost-bot\", \"task\": \"不存在\"}]</dispatch>")
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
		botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: run,
	}
	seedReadySession(rt, "bot-fe")
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	if res := h.requestSpaceWake(spaceWakeRequest{
		Key: spaceSessionKey(sp.ID, sessionID, spaceLeaderBotID), To: "bot-fe", Reason: "修按钮",
	}); !res.OK {
		t.Fatalf("space_wake rejected: %+v", res)
	}
	h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})

	waitSpacePrompt(t, prompts)
	h.spaceRunWG.Wait()

	foundWarn := false
	for _, ev := range h.spaces.transcript(runKey) {
		if ev["type"] == "notice" {
			if text, _ := ev["text"].(string); strings.Contains(text, "ghost-bot") {
				foundWarn = true
				break
			}
		}
	}
	if !foundWarn {
		t.Fatalf("expected invalid dispatch target warning for ghost-bot")
	}
}

func TestUnclosedDispatchRecoverySuppressesNoiseAndStripsDriftedTags(t *testing.T) {
	t.Run("clean unclosed recovery with drifted tags emits no warn", func(t *testing.T) {
		h, api := newTestSpaceHost(t)
		sp := newWakeTestSpace(t, h, api, "agent")
		sessionID := sp.ActiveSessionID
		runKey := spaceRunKey(sp.ID, sessionID)
		run := &spaceRun{
			runID:     "run-lead-drifted",
			spaceID:   sp.ID,
			sessionID: sessionID,
			botID:     spaceLeaderBotID,
			botName:   "产品经理",
			isLead:    true,
			source:    "lead",
			chainID:   "chain-drifted",
			startedAt: now(),
			handoffs:  map[string]*spaceHandoff{},
		}
		run.textBuf.WriteString("按设计稿落地。\n\n<dispatch>\n[{\"to\": \"bot-fe\", \"task\": \"实现浅色 splash\"}]\n</parameter>\n</function>\n</tool_call>")
		h.spaceMu.Lock()
		rt := h.spaceRuntimeLocked(runKey)
		rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
			botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: run,
		}
		seedReadySession(rt, "bot-fe")
		h.spaceMu.Unlock()

		prompts := captureSpacePrompts(t, h)
		h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})

		prompt := waitSpacePrompt(t, prompts)
		h.spaceRunWG.Wait()
		if !strings.Contains(promptTextOf(t, prompt), "实现浅色 splash") {
			t.Fatalf("worker did not receive recovered dispatch task: %s", promptTextOf(t, prompt))
		}
		for _, ev := range h.spaces.transcript(runKey) {
			if ev["type"] == "notice" && ev["level"] == "warn" {
				t.Fatalf("unexpected warn notice for cleanly recovered unclosed dispatch: %+v", ev)
			}
		}
		updated, ok := h.spaces.get(sp.ID)
		if !ok {
			t.Fatal("space missing")
		}
		if strings.Contains(updated.Preview, "</function>") || strings.Contains(updated.Preview, "</tool_call>") || strings.Contains(updated.Preview, "</parameter>") {
			t.Fatalf("drifted XML tags leaked into space preview: %q", updated.Preview)
		}
		if !strings.Contains(updated.Preview, "按设计稿落地。") {
			t.Fatalf("expected clean prose in preview, got %q", updated.Preview)
		}
	})

	t.Run("truncated unclosed block still warns", func(t *testing.T) {
		h, api := newTestSpaceHost(t)
		sp := newWakeTestSpace(t, h, api, "agent")
		sessionID := sp.ActiveSessionID
		runKey := spaceRunKey(sp.ID, sessionID)
		run := &spaceRun{
			runID:     "run-lead-truncated",
			spaceID:   sp.ID,
			sessionID: sessionID,
			botID:     spaceLeaderBotID,
			botName:   "产品经理",
			isLead:    true,
			source:    "lead",
			chainID:   "chain-truncated",
			startedAt: now(),
			handoffs:  map[string]*spaceHandoff{},
		}
		run.textBuf.WriteString("准备派发\n<dispatch>\n[{\"to\": \"bot-fe\", \"task\":")
		h.spaceMu.Lock()
		rt := h.spaceRuntimeLocked(runKey)
		rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
			botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: run,
		}
		h.spaceMu.Unlock()

		h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})
		h.spaceRunWG.Wait()

		foundWarn := false
		for _, ev := range h.spaces.transcript(runKey) {
			if ev["type"] == "notice" && ev["level"] == "warn" {
				if text, _ := ev["text"].(string); strings.Contains(text, "无法解析的 <dispatch>") {
					foundWarn = true
				}
			}
		}
		if !foundWarn {
			t.Fatalf("expected malformed dispatch warning for truncated unclosed block")
		}
	})

	t.Run("unclosed empty dispatch still warns", func(t *testing.T) {
		h, api := newTestSpaceHost(t)
		sp := newWakeTestSpace(t, h, api, "agent")
		sessionID := sp.ActiveSessionID
		runKey := spaceRunKey(sp.ID, sessionID)
		run := &spaceRun{
			runID:     "run-lead-empty",
			spaceID:   sp.ID,
			sessionID: sessionID,
			botID:     spaceLeaderBotID,
			botName:   "产品经理",
			isLead:    true,
			source:    "lead",
			chainID:   "chain-empty",
			startedAt: now(),
			handoffs:  map[string]*spaceHandoff{},
		}
		run.textBuf.WriteString("准备派发\n<dispatch>\n[{\"to\": \"\", \"task\": \"\"}]\n</tool_call>")
		h.spaceMu.Lock()
		rt := h.spaceRuntimeLocked(runKey)
		rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
			botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: run,
		}
		h.spaceMu.Unlock()

		h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})
		h.spaceRunWG.Wait()

		foundWarn := false
		for _, ev := range h.spaces.transcript(runKey) {
			if ev["type"] == "notice" && ev["level"] == "warn" {
				if text, _ := ev["text"].(string); strings.Contains(text, "未解析出有效任务") {
					foundWarn = true
				}
			}
		}
		if !foundWarn {
			t.Fatalf("expected empty dispatch warning for unclosed empty block")
		}
	})
}

func TestSpaceSessionDoneOnlyPushesWhenIdle(t *testing.T) {
	h, api := newTestSpaceHost(t)
	var donePushes []Push
	origPush := h.opts.Push
	h.opts.Push = func(p Push) {
		if p.Kind == "space_done" {
			donePushes = append(donePushes, p)
		}
		if origPush != nil {
			origPush(p)
		}
	}

	sp := newWakeTestSpace(t, h, api, "agent")
	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)

	// 1) Leader finishes with <dispatch>: must NOT emit space_done yet.
	leadRun := &spaceRun{
		runID:     "run-lead-1",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     spaceLeaderBotID,
		botName:   "超管",
		isLead:    true,
		source:    "lead",
		chainID:   "chain-done",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	leadRun.textBuf.WriteString("派发给前端\n<dispatch>[{\"to\": \"bot-fe\", \"task\": \"修按钮\"}]</dispatch>")
	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
		botID: spaceLeaderBotID, status: "running", acpSessionID: "acp-leader", pending: map[string]bool{}, activeRun: leadRun,
	}
	seedReadySession(rt, "bot-fe")
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)
	h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})
	waitSpacePrompt(t, prompts)
	h.spaceRunWG.Wait()

	if len(donePushes) != 0 {
		t.Fatalf("space_done pushed prematurely after leader dispatch: %+v", donePushes)
	}

	// 2) Worker finishes inside batch: triggers leader callback, still must NOT emit space_done.
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "end_turn"})
	waitSpacePrompt(t, prompts)
	h.spaceRunWG.Wait()

	if len(donePushes) != 0 {
		t.Fatalf("space_done pushed prematurely after batch worker finished: %+v", donePushes)
	}

	// 3) Leader callback finishes with plain text: entire session is idle, MUST emit space_done once.
	h.finishSpaceRun(sp.ID, sessionID, spaceLeaderBotID, Event{"type": "turn_end", "stopReason": "end_turn"})
	h.spaceRunWG.Wait()

	if len(donePushes) != 1 {
		t.Fatalf("expected 1 space_done push after full collaboration settled, got %d: %+v", len(donePushes), donePushes)
	}
	if donePushes[0].SpaceID != sp.ID || donePushes[0].SessionID != sessionID || donePushes[0].SpaceDone == nil || donePushes[0].SpaceDone.Outcome != "done" {
		t.Fatalf("unexpected space_done payload: %+v", donePushes[0])
	}

	// 4) Cancelled run must NOT emit space_done.
	cancelRun := &spaceRun{
		runID:     "run-cancel",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		chainID:   "chain-cancel",
		startedAt: now(),
		handoffs:  map[string]*spaceHandoff{},
	}
	h.spaceMu.Lock()
	rt.sessions["bot-fe"].activeRun = cancelRun
	rt.sessions["bot-fe"].status = "running"
	h.spaceMu.Unlock()
	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "cancelled"})
	h.spaceRunWG.Wait()

	if len(donePushes) != 1 {
		t.Fatalf("cancelled run should not emit space_done, got %d pushes", len(donePushes))
	}
}
