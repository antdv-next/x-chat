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
	"testing"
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
