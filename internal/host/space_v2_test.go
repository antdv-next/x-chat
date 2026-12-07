package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSpaceV2CanonicalShardAndResume(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "分片", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	events := []Event{
		{"type": "bot_run_start", "runId": "run-1", "botId": "bot-lead", "botName": "架构师"},
		{"type": "message_delta", "runId": "run-1", "text": "hel"},
		{"type": "message_delta", "runId": "run-1", "text": "lo"},
		{"type": "tool_call", "runId": "run-1", "toolCall": map[string]any{"toolCallId": "call-1", "status": "pending"}},
		{"type": "tool_call_update", "runId": "run-1", "toolCall": map[string]any{"toolCallId": "call-1", "status": "completed"}},
		{"type": "bot_run_end", "runId": "run-1", "stopReason": "end_turn"},
	}
	if _, err := h.spaces.append(runKey, events...); err != nil {
		t.Fatal(err)
	}
	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if detail.StorageState != SpaceStorageV2 || detail.Events != nil || len(detail.Items) != 1 {
		t.Fatalf("unexpected paged open: %+v", detail)
	}
	shard, err := api.GetSpaceShard(sp.ID, detail.Session.ID, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(shard.Events) != 4 {
		t.Fatalf("expected canonical delta/tool folding, got %+v", shard.Events)
	}
	if shard.Events[1]["text"] != "hello" {
		t.Fatalf("delta not folded: %+v", shard.Events[1])
	}
	call := shard.Events[2]["toolCall"].(map[string]any)
	if call["status"] != "completed" {
		t.Fatalf("tool update missing: %+v", call)
	}
	resume, err := api.ResumeSpaceStream(sp.ID, detail.Session.ID, 3)
	if err != nil || !resume.Complete || len(resume.Shards) != 1 || resume.LatestSeq != 6 {
		t.Fatalf("unexpected resume: %+v, %v", resume, err)
	}
	resume, err = api.ResumeSpaceStream(sp.ID, detail.Session.ID, 6)
	if err != nil || resume.Items == nil || resume.Shards == nil || len(resume.Shards) != 0 || resume.NextAfterSeq != 6 {
		t.Fatalf("unexpected empty resume: %+v, %v", resume, err)
	}
	resume, err = api.ResumeSpaceStream(sp.ID, detail.Session.ID, 99)
	if err != nil || !resume.ResetRequired {
		t.Fatalf("future cursor should reset: %+v, %v", resume, err)
	}
}

func TestSpaceV2BatchWriteKeepsPagesOrdered(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "批量分页", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	const count = spaceV2IndexMaxItems*2 + 5
	events := make([]Event, 0, count)
	for i := 0; i < count; i++ {
		events = append(events, Event{"type": "user_message", "id": fmt.Sprintf("batch-%04d", i), "text": fmt.Sprintf("batch message %d", i)})
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.append(events...); err != nil {
		t.Fatal(err)
	}
	if err := repo.flush(); err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := newSpaceSessionRepository(h.spaces, sp.ID, sp.ActiveSessionID, SpaceSession{ID: sp.ActiveSessionID, Name: "批量分页"})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	page := reopened.latestPage
	if page == nil {
		t.Fatal("missing latest page")
	}
	seen := make(map[string]bool)
	previousPageMin := int64(count + 1)
	for page != nil {
		if len(page.Items) == 0 {
			t.Fatal("empty indexed page")
		}
		var previousSeq int64
		for _, item := range page.Items {
			if seen[item.ItemID] {
				t.Fatalf("duplicate item %s across pages", item.ItemID)
			}
			seen[item.ItemID] = true
			if item.SeqStart <= previousSeq {
				t.Fatalf("page order regressed at %s: %d after %d", item.ItemID, item.SeqStart, previousSeq)
			}
			if !item.Shard.Sealed {
				t.Fatalf("batch item %s was not sealed", item.ItemID)
			}
			previousSeq = item.SeqStart
		}
		if page.Items[0].SeqStart >= previousPageMin {
			t.Fatalf("page ranges overlap or are out of order: %d after %d", page.Items[0].SeqStart, previousPageMin)
		}
		previousPageMin = page.Items[0].SeqStart
		if page.PrevPage == "" {
			break
		}
		page, err = reopened.readPage(page.PrevPage)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != count {
		t.Fatalf("got %d indexed items, want %d", len(seen), count)
	}
}

func TestSpaceV2PagesLateOutputAndRecovery(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "分页", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	for i := 0; i < spaceV2IndexMaxItems+5; i++ {
		if _, err := h.spaces.append(runKey, Event{"type": "user_message", "id": fmt.Sprintf("m-%d", i), "text": fmt.Sprintf("message %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Items) != 5 || !detail.HasMore || detail.NextBeforeSeq != spaceV2IndexMaxItems+1 {
		t.Fatalf("unexpected bounded head: items=%d hasMore=%v cursor=%d", len(detail.Items), detail.HasMore, detail.NextBeforeSeq)
	}
	page, err := api.GetSpaceIndexPageBySeq(sp.ID, detail.Session.ID, detail.NextBeforeSeq)
	if err != nil || len(page.Items) != spaceV2IndexMaxItems || page.HasMore {
		t.Fatalf("unexpected older page: len=%d hasMore=%v err=%v", len(page.Items), page.HasMore, err)
	}
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "late-run"},
		Event{"type": "bot_run_end", "runId": "late-run", "stopReason": "end_turn"},
		Event{"type": "message_delta", "runId": "late-run", "text": "late"},
	); err != nil {
		t.Fatal(err)
	}
	shard, err := api.GetSpaceShard(sp.ID, detail.Session.ID, "late-run")
	if err != nil || len(shard.Events) != 3 || shard.Events[2]["text"] != "late" {
		t.Fatalf("late output not appended immutably: %+v %v", shard, err)
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}
	h.spaces.mu.Lock()
	delete(h.spaces.repos, runKey)
	h.spaces.mu.Unlock()
	if _, err := h.spaces.append(runKey, Event{"type": "message_delta", "runId": "late-run", "text": " again"}); err != nil {
		t.Fatal(err)
	}
	shard, err = api.GetSpaceShard(sp.ID, detail.Session.ID, "late-run")
	if err != nil || shard.Events[2]["text"] != "late again" {
		t.Fatalf("late delta identity lost after recovery: %+v %v", shard, err)
	}
}

func TestSpaceV2ResumePagesLargeHistory(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "resume 分页", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	for i := 0; i < spaceV2ResumeMaxItems+6; i++ {
		if _, err := h.spaces.append(runKey, Event{"type": "user_message", "id": fmt.Sprintf("resume-%03d", i), "text": "message"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := api.ResumeSpaceStream(sp.ID, sp.ActiveSessionID, 0)
	if err != nil || first.Complete || len(first.Shards) != spaceV2ResumeMaxItems || first.NextAfterSeq != spaceV2ResumeMaxItems {
		t.Fatalf("unexpected first resume page: complete=%v shards=%d next=%d err=%v", first.Complete, len(first.Shards), first.NextAfterSeq, err)
	}
	second, err := api.ResumeSpaceStream(sp.ID, sp.ActiveSessionID, first.NextAfterSeq)
	if err != nil || !second.Complete || len(second.Shards) != 6 || second.NextAfterSeq != second.LatestSeq {
		t.Fatalf("unexpected second resume page: complete=%v shards=%d next=%d err=%v", second.Complete, len(second.Shards), second.NextAfterSeq, err)
	}
}

func TestSpaceV2ResumeCursorDoesNotSkipOverlappingItems(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "重叠恢复", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	for i := 0; i < spaceV2ResumeMaxItems-1; i++ {
		if _, err := h.spaces.append(runKey, Event{"type": "user_message", "id": fmt.Sprintf("before-%03d", i), "text": "before"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "long-run"},
		Event{"type": "user_message", "id": "after-0", "text": "after"},
		Event{"type": "user_message", "id": "after-1", "text": "after"},
		Event{"type": "message_delta", "runId": "long-run", "text": "late"},
	); err != nil {
		t.Fatal(err)
	}
	first, err := api.ResumeSpaceStream(sp.ID, sp.ActiveSessionID, 0)
	if err != nil || first.Complete || len(first.Shards) != spaceV2ResumeMaxItems || first.NextAfterSeq != spaceV2ResumeMaxItems {
		t.Fatalf("unexpected first overlapping resume page: complete=%v shards=%d next=%d err=%v", first.Complete, len(first.Shards), first.NextAfterSeq, err)
	}
	second, err := api.ResumeSpaceStream(sp.ID, sp.ActiveSessionID, first.NextAfterSeq)
	if err != nil || !second.Complete {
		t.Fatalf("unexpected second overlapping resume page: %+v %v", second, err)
	}
	seen := map[string]bool{}
	for _, shard := range append(first.Shards, second.Shards...) {
		seen[shard.Item.ItemID] = true
	}
	for i := 0; i < spaceV2ResumeMaxItems-1; i++ {
		if !seen[fmt.Sprintf("before-%03d", i)] {
			t.Fatalf("missing pre-cursor item %d", i)
		}
	}
	if !seen["long-run"] || !seen["after-0"] || !seen["after-1"] {
		t.Fatalf("overlapping resume skipped items: %#v", seen)
	}
}

func TestSpaceV2RestartsActiveRunFromOlderPage(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "跨页恢复", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	if _, err := h.spaces.append(runKey, Event{"type": "bot_run_start", "runId": "long-run", "botId": "bot-lead", "botName": "Lead"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < spaceV2IndexMaxItems+1; i++ {
		if _, err := h.spaces.append(runKey, Event{"type": "user_message", "id": fmt.Sprintf("rotate-%03d", i), "text": "rotate"}); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}
	h.spaces.mu.Lock()
	delete(h.spaces.repos, runKey)
	h.spaces.mu.Unlock()
	if _, err := h.spaces.append(runKey,
		Event{"type": "message_delta", "runId": "long-run", "text": "after restart"},
		Event{"type": "bot_run_end", "runId": "long-run", "stopReason": "end_turn"},
	); err != nil {
		t.Fatal(err)
	}
	repo, err = h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	locator, err := repo.readLocator("long-run")
	if err != nil {
		t.Fatal(err)
	}
	if locator.Item.SeqStart != 1 || locator.Item.SeqEnd != spaceV2IndexMaxItems+4 {
		t.Fatalf("active run locator was recreated: %+v", locator.Item)
	}
	shard, err := repo.shard("long-run")
	if err != nil || len(shard.Events) != 3 || shard.Events[1]["text"] != "after restart" {
		t.Fatalf("unexpected recovered run shard: %+v err=%v", shard, err)
	}
	seen := map[string]bool{}
	page := repo.latestPage
	for page != nil {
		for _, item := range page.Items {
			if seen[item.ItemID] {
				t.Fatalf("item %s indexed more than once across pages", item.ItemID)
			}
			seen[item.ItemID] = true
		}
		if page.PrevPage == "" {
			break
		}
		page, err = repo.readPage(page.PrevPage)
		if err != nil {
			t.Fatal(err)
		}
	}
	transcript, err := repo.fullTranscript()
	if err != nil {
		t.Fatal(err)
	}
	starts := 0
	for _, event := range transcript {
		if spaceEventType(event) == "bot_run_start" && spaceString(event, "runId") == "long-run" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("recovered run appears %d times", starts)
	}
}

func TestSpaceV2RecoversTruncatedUncommittedTail(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "尾部恢复", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "recover-run"},
		Event{"type": "message_delta", "runId": "recover-run", "text": "kept"},
	); err != nil {
		t.Fatal(err)
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	active := repo.active["recover-run"]
	if active == nil || active.file == nil {
		t.Fatal("missing active run")
	}
	full := filepath.Join(h.spaces.sessionDir(sp.ID, sp.ActiveSessionID), filepath.FromSlash(active.ref.Path))
	tail, err := os.OpenFile(full, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tail.Write([]byte{0, 0, 0, 32, '{'}); err != nil {
		t.Fatal(err)
	}
	if err := tail.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}
	h.spaces.mu.Lock()
	delete(h.spaces.repos, runKey)
	h.spaces.mu.Unlock()
	reopened, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatalf("reopen after uncommitted tail failed: %v", err)
	}
	defer reopened.close()
	if _, err := h.spaces.append(runKey, Event{"type": "message_delta", "runId": "recover-run", "text": " again"}); err != nil {
		t.Fatal(err)
	}
	shard, err := api.GetSpaceShard(sp.ID, sp.ActiveSessionID, "recover-run")
	if err != nil || len(shard.Events) != 2 || shard.Events[1]["text"] != "kept again" {
		t.Fatalf("unexpected recovered shard: %+v %v", shard, err)
	}
}

func TestSpaceV2FlushRetriesSealedLocatorFailure(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "持久化重试", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	repo, err := h.spaces.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	originalWrite := repo.write
	failLocator := true
	repo.write = func(filename string, data []byte) error {
		if failLocator && strings.HasSuffix(filename, ".ref.json") {
			return errors.New("synthetic locator failure")
		}
		return originalWrite(filename, data)
	}
	if _, err := repo.append(Event{"type": "user_message", "id": "retry-user", "text": "retry"}); err == nil {
		t.Fatal("persistence failure was reported as success")
	}
	failLocator = false
	if err := repo.flush(); err != nil {
		t.Fatal(err)
	}
	locator, err := repo.readLocator("retry-user")
	if err != nil || !locator.Item.Shard.Sealed {
		t.Fatalf("sealed locator was not retried: %+v err=%v", locator, err)
	}
}

func TestSpaceV2RotatesLongActiveShard(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "长 run 分片", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	chunk := strings.Repeat("x", 768<<10)
	if _, err := h.spaces.append(runKey, Event{"type": "bot_run_start", "runId": "long-active"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := h.spaces.append(runKey, Event{"type": "message_delta", "runId": "long-active", "text": chunk}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.spaces.append(runKey, Event{"type": "bot_run_end", "runId": "long-active", "stopReason": "end_turn"}); err != nil {
		t.Fatal(err)
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	locator, err := repo.readLocator("long-active")
	if err != nil {
		t.Fatal(err)
	}
	if len(locator.Item.Shard.Parts) < 2 {
		t.Fatalf("long active shard did not rotate: %+v", locator.Item.Shard)
	}
	shard, err := repo.shard("long-active")
	if err != nil {
		t.Fatal(err)
	}
	if len(shard.Events) != 3 || shard.Events[1]["text"] != strings.Repeat(chunk, 4) {
		t.Fatalf("rotated shard did not fold correctly: events=%d", len(shard.Events))
	}
}

func TestSpaceV2ToolDetailAndArtifactRange(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "懒加载", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	large := strings.Repeat("tool-output-", 10000)
	content := []any{
		map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": large + "first"}},
	}
	if _, err := h.spaces.append(runKey, Event{"type": "tool_call", "runId": "run-1", "toolCall": map[string]any{
		"toolCallId": "call-large", "rawInput": large, "content": content,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.spaces.append(runKey, Event{"type": "tool_call_update", "runId": "run-1", "toolCall": map[string]any{
		"toolCallId": "call-large", "rawOutput": large + "output",
		"content": []any{
			map[string]any{"type": "content", "content": map[string]any{"type": "image", "data": ""}},
			map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": large + "second"}},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	shard, err := api.GetSpaceShard(sp.ID, detail.Session.ID, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(shard)
	if bytes.Contains(encoded, []byte(large)) {
		t.Fatal("large tool output remained inline")
	}
	files, _ := filepath.Glob(filepath.Join(h.spaces.sessionDir(sp.ID, sp.ActiveSessionID), "tool-details", "*"))
	t.Logf("tool detail files: %v", files)
	loaded, err := api.GetSpaceToolDetail(sp.ID, detail.Session.ID, "call-large")
	if err != nil || loaded.Data["rawInput"] != large || loaded.Data["rawOutput"] != large+"output" {
		t.Fatalf("tool detail round trip failed: %v", err)
	}
	contentDetails, ok := loaded.Data["content"].([]any)
	if !ok || len(contentDetails) != 2 {
		t.Fatalf("multiple tool content blocks were not preserved: %#v", loaded.Data["content"])
	}
	if _, err := api.GetSpaceToolDetail(sp.ID, detail.Session.ID, "../call-large"); err == nil {
		t.Fatal("path traversal accepted")
	}
	artifact := &spaceArtifactStore{root: h.spaces.sessionDir(sp.ID, detail.Session.ID)}
	if _, err := artifact.Put([]byte("0123456789"), "application/octet-stream"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/space/artifact/"+sp.ID+"/"+detail.Session.ID+"/"+sha256Hex([]byte("0123456789")), nil)
	req.SetPathValue("space", sp.ID)
	req.SetPathValue("session", detail.Session.ID)
	req.SetPathValue("artifact", sha256Hex([]byte("0123456789")))
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	api.serveSpaceArtifact(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "2345" {
		t.Fatalf("artifact range failed: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header: %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("missing restrictive CSP header: %q", csp)
	}
}

func TestSpaceV2CorruptionAndOpenState(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "恢复", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "open-run"},
		Event{"type": "permission_request", "runId": "open-run", "requestId": "req-1", "toolCall": map[string]any{"toolCallId": "call-1", "title": "write"}},
	); err != nil {
		t.Fatal(err)
	}
	repo, _ := h.spaces.repositoryForRunKey(runKey, false)
	manifest, _, _, _, _ := repo.openSummary()
	if len(manifest.OpenRuns) != 1 || len(manifest.PendingPermissions) != 1 {
		t.Fatalf("open state missing: %+v", manifest)
	}
	if _, err := h.spaces.append(runKey,
		Event{"type": "permission_resolved", "runId": "open-run", "requestId": "req-1"},
		Event{"type": "bot_run_end", "runId": "open-run", "stopReason": "end_turn"},
	); err != nil {
		t.Fatal(err)
	}
	repo, _ = h.spaces.repositoryForRunKey(runKey, false)
	manifest, _, _, _, _ = repo.openSummary()
	if len(manifest.OpenRuns) != 0 || len(manifest.PendingPermissions) != 0 {
		t.Fatalf("open state not cleared: %+v", manifest)
	}
	locator, err := repo.readLocator("open-run")
	if err != nil {
		t.Fatal(err)
	}
	part := locator.Item.Shard.Parts[0]
	shardPath := filepath.Join(h.spaces.sessionDir(sp.ID, sp.ActiveSessionID), filepath.FromSlash(part.Path))
	data, err := os.ReadFile(shardPath)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(shardPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.shard("open-run"); err == nil {
		t.Fatal("corrupt record accepted")
	}
}

func TestSpacePermissionRequestSlimmedToSummary(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "权限瘦身", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	huge := strings.Repeat("payload-", 5000)
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "perm-run", "botId": "bot-lead", "botName": "架构师"},
		Event{
			"type":      "permission_request",
			"runId":     "perm-run",
			"requestId": "req-slim",
			"toolCall": map[string]any{
				"toolCallId": "tc-1",
				"title":      "Write file",
				"kind":       "edit",
				"status":     "pending",
				"locations":  []any{map[string]any{"path": "src/app.ts"}},
				"rawInput":   huge,
				"rawOutput":  huge,
				"content":    []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": huge}}},
			},
		},
		Event{"type": "bot_run_end", "runId": "perm-run", "stopReason": "end_turn"},
	); err != nil {
		t.Fatal(err)
	}
	shard, err := api.GetSpaceShard(sp.ID, sp.ActiveSessionID, "perm-run")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(shard)
	if bytes.Contains(encoded, []byte("payload-")) {
		t.Fatal("permission_request retained bloated rawInput/rawOutput/content")
	}
	perm := shard.Events[1]
	if perm["toolCallId"] != "tc-1" {
		t.Fatalf("expected top-level toolCallId reference, got %+v", perm)
	}
	call, _ := perm["toolCall"].(map[string]any)
	if call["title"] != "Write file" || call["kind"] != "edit" || call["locations"] == nil {
		t.Fatalf("permission summary fields missing: %+v", call)
	}
	if _, exists := call["rawInput"]; exists {
		t.Fatal("permission_request toolCall still contains rawInput")
	}
	if _, exists := call["content"]; exists {
		t.Fatal("permission_request toolCall still contains content")
	}
}

func TestSpaceOpenLegacyTriggersBackgroundMigration(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "只读迁移", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an existing pre-v2 session on disk before opening.
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	h.spaces.flush()
	h.spaces.mu.Lock()
	delete(h.spaces.events, runKey)
	delete(h.spaces.streams, runKey)
	delete(h.spaces.seqs, runKey)
	h.spaces.mu.Unlock()
	sessDir := h.spaces.sessionDir(sp.ID, sp.ActiveSessionID)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := []Event{
		{"type": "user_message", "id": "u-1", "seq": int64(1), "t": int64(100), "blocks": []any{map[string]any{"type": "text", "text": "hello legacy"}}},
	}
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(sessDir, "transcript.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// First open returns legacy immediately and schedules background migration.
	first, err := api.OpenSpace(sp.ID, sp.ActiveSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if first.StorageState != SpaceStorageLegacy || len(first.Events) != 1 {
		t.Fatalf("expected initial legacy open, got state=%q events=%d", first.StorageState, len(first.Events))
	}

	// Wait for background migration goroutine to finish.
	h.spaceRunWG.Wait()

	// Next open serves v2 paged storage directly.
	second, err := api.OpenSpace(sp.ID, sp.ActiveSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if second.StorageState != SpaceStorageV2 || len(second.Items) != 1 || second.Events != nil {
		t.Fatalf("expected v2 after background migration, got state=%q items=%d events=%d", second.StorageState, len(second.Items), len(second.Events))
	}
}

func TestSpaceStoreRepoLRUEviction(t *testing.T) {
	h, api := newTestSpaceHost(t)
	h.spaces.maxRepos = 2
	sp, err := api.CreateSpace(SpaceInput{Name: "LRU", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := api.NewSpaceSession(sp.ID, "S2")
	if err != nil {
		t.Fatal(err)
	}
	s3, err := api.NewSpaceSession(sp.ID, "S3")
	if err != nil {
		t.Fatal(err)
	}

	for _, sid := range []string{sp.ActiveSessionID, s2.ID, s3.ID} {
		rk := spaceRunKey(sp.ID, sid)
		if _, err := h.spaces.append(rk, Event{"type": "user_message", "id": "u-" + sid, "text": "hi"}); err != nil {
			t.Fatal(err)
		}
	}

	h.spaces.mu.Lock()
	loaded := len(h.spaces.repos)
	_, firstPresent := h.spaces.repos[spaceRunKey(sp.ID, sp.ActiveSessionID)]
	h.spaces.mu.Unlock()
	if loaded != 2 {
		t.Fatalf("expected repo LRU cap of 2, got %d", loaded)
	}
	if firstPresent {
		t.Fatal("expected oldest idle session repository to be evicted")
	}

	// Evicted session still opens cleanly from disk.
	detail, err := api.OpenSpace(sp.ID, sp.ActiveSessionID)
	if err != nil || detail.StorageState != SpaceStorageV2 || len(detail.Items) != 1 {
		t.Fatalf("reopening evicted session failed: %+v err=%v", detail, err)
	}
}

func TestSpaceV2ArtifactGC(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "GC", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	bigText := strings.Repeat("keep-me-", 4096)
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "gc-run"},
		Event{
			"type":  "tool_call",
			"runId": "gc-run",
			"toolCall": map[string]any{
				"toolCallId": "tc-gc",
				"content": []any{
					map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": bigText}},
				},
			},
		},
		Event{"type": "bot_run_end", "runId": "gc-run", "stopReason": "end_turn"},
	); err != nil {
		t.Fatal(err)
	}

	root := h.spaces.sessionDir(sp.ID, sp.ActiveSessionID)
	artifacts := &spaceArtifactStore{root: root}
	orphanRef, err := artifacts.Put([]byte("orphan-unreferenced-payload"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	keptID := sha256Hex([]byte(bigText))

	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	removed, err := repo.gcArtifacts()
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 orphan artifact removed, got %d", removed)
	}
	if _, err := artifacts.Get(orphanRef.ArtifactID); err == nil {
		t.Fatal("orphan artifact was not deleted by GC")
	}
	if got, err := artifacts.Get(keptID); err != nil || string(got) != bigText {
		t.Fatalf("referenced artifact was damaged or removed: err=%v len=%d", err, len(got))
	}
}

func TestSpaceV2PageChainSurvivesRestart(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "页链重启", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	const count = spaceV2IndexMaxItems + 5
	for i := range count {
		if _, err := h.spaces.append(runKey, Event{"type": "user_message", "id": fmt.Sprintf("chain-%04d", i), "text": "message"}); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}
	h.spaces.mu.Lock()
	delete(h.spaces.repos, runKey)
	h.spaces.mu.Unlock()

	reopened, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	events, err := reopened.fullTranscript()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != count {
		t.Fatalf("reopened transcript has %d events, want %d", len(events), count)
	}
	pageID := reopened.manifest.FirstPage
	pages := 0
	for pageID != "" {
		page, err := reopened.readPage(pageID)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		pageID = page.NextPage
	}
	if pages != 2 {
		t.Fatalf("forward page chain has %d pages, want 2", pages)
	}
}

func TestSpaceV2FailedBatchDoesNotReuseSequence(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "批次失败", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	repo, err := h.spaces.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	locator := filepath.Join(h.spaces.sessionDir(sp.ID, sp.ActiveSessionID), "shards", spaceItemKey("broken")+".ref.json")
	if err := os.MkdirAll(filepath.Dir(locator), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(locator, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.append(
		Event{"type": "user_message", "id": "batch-first", "text": "first"},
		Event{"type": "message_delta", "runId": "broken", "text": "boom"},
	); err == nil {
		t.Fatal("corrupt locator did not fail the batch")
	}
	if _, err := repo.append(Event{"type": "user_message", "id": "batch-next", "text": "next"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.flush(); err != nil {
		t.Fatal(err)
	}
	if err := repo.close(); err != nil {
		t.Fatal(err)
	}
	h.spaces.mu.Lock()
	delete(h.spaces.repos, runKey)
	h.spaces.mu.Unlock()
	reopened, err := h.spaces.repositoryForRunKey(runKey, false)
	if err != nil {
		t.Fatal(err)
	}
	events, err := reopened.fullTranscript()
	if err != nil {
		t.Fatalf("transcript unreadable after failed batch: %v", err)
	}
	seen := map[int64]bool{}
	for _, event := range events {
		seq := eventSeq(event)
		if seen[seq] {
			t.Fatalf("sequence %d was reused after a failed batch", seq)
		}
		seen[seq] = true
	}
	if !seen[1] || !seen[3] {
		t.Fatalf("unexpected recovered sequences: %#v", seen)
	}
}

func TestSpaceV2StoreLockOrderDoesNotDeadlock(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "锁序", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	repo, err := h.spaces.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	originalWrite := repo.write
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	repo.write = func(filename string, data []byte) error {
		if strings.HasSuffix(filename, ".ref.json") {
			once.Do(func() { close(entered) })
			<-release
		}
		return originalWrite(filename, data)
	}
	done := make(chan error, 1)
	go func() {
		_, err := repo.append(Event{"type": "notice", "id": "lock-notice", "text": "x"})
		done <- err
	}()
	<-entered
	readDone := make(chan struct{})
	go func() {
		_, _ = h.spaces.repositoryForRunKey(runKey, true)
		close(readDone)
	}()
	time.Sleep(100 * time.Millisecond)
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock: repository reader locked out the writer")
	}
	select {
	case <-readDone:
	case <-time.After(3 * time.Second):
		t.Fatal("reader did not finish")
	}
}

func TestSpaceOpenLegacyAfterMigrationFailureServesLegacyEvents(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "迁移失败回退", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	h.spaces.flush()
	h.spaces.mu.Lock()
	delete(h.spaces.events, runKey)
	delete(h.spaces.streams, runKey)
	delete(h.spaces.seqs, runKey)
	h.spaces.mu.Unlock()
	sessDir := h.spaces.sessionDir(sp.ID, sp.ActiveSessionID)
	if err := os.Remove(filepath.Join(sessDir, "session.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	legacy := []Event{{"type": "user_message", "id": "u-legacy", "seq": int64(1), "t": int64(100), "blocks": []any{map[string]any{"type": "text", "text": "legacy survives"}}}}
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(sessDir, "transcript.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	originalWrite := spaceMigrationAtomicWrite
	t.Cleanup(func() { spaceMigrationAtomicWrite = originalWrite })
	spaceMigrationAtomicWrite = func(filename string, data []byte) error {
		if filepath.Base(filename) == "session.json" && bytes.Contains(data, []byte(`"storageState": "v2"`)) {
			return errors.New("synthetic migration failure")
		}
		return originalWrite(filename, data)
	}
	repo, err := h.spaces.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	if repo.storageState() != SpaceStorageLegacy {
		t.Fatalf("failed migration published a %q repository", repo.storageState())
	}
	detail, err := api.OpenSpace(sp.ID, sp.ActiveSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.StorageState != SpaceStorageLegacy || len(detail.Events) != 1 || detail.Events[0]["id"] != "u-legacy" {
		t.Fatalf("open lost legacy events after migration failure: state=%q events=%+v", detail.StorageState, detail.Events)
	}
}

func TestSpaceV2LateEventStampsEventIDForLivePush(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{Name: "晚到事件 ID", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead"}})
	if err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)
	if _, err := h.spaces.append(runKey,
		Event{"type": "bot_run_start", "runId": "lead-run", "botId": "bot-lead", "botName": "Lead"},
		Event{"type": "bot_run_end", "runId": "lead-run", "stopReason": "end_turn"},
	); err != nil {
		t.Fatal(err)
	}
	stamped, err := h.spaces.append(runKey, Event{
		"type":    "space_dispatch",
		"runId":   "lead-run",
		"botId":   "bot-lead",
		"batchId": "batch-1",
		"dispatches": []map[string]any{
			{"runId": "worker-1", "botId": "bot-worker", "botName": "Worker", "task": "do it"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(stamped) != 1 {
		t.Fatalf("expected 1 stamped event, got %d", len(stamped))
	}
	pushedID := spaceString(stamped[0], "eventId")
	if pushedID == "" {
		t.Fatalf("late space_dispatch push missing eventId: %+v", stamped[0])
	}
	shard, err := api.GetSpaceShard(sp.ID, sp.ActiveSessionID, "lead-run")
	if err != nil {
		t.Fatal(err)
	}
	if len(shard.Events) != 3 {
		t.Fatalf("expected 3 events in shard, got %d", len(shard.Events))
	}
	if persistedID := spaceString(shard.Events[2], "eventId"); persistedID != pushedID {
		t.Fatalf("pushed eventId %q != persisted eventId %q", pushedID, persistedID)
	}
}
