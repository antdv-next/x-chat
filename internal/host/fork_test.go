package host

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// seedForkParent stores one conversation with three turns: two finished ones
// (the second carrying a resolved permission request) and one still streaming.
func seedForkParent(t *testing.T, h *Host) Meta {
	t.Helper()
	m := Meta{
		ID:             "parent",
		Title:          "重构下载功能",
		AgentID:        "codebuddy",
		AgentName:      "CodeBuddy",
		Cwd:            "/tmp/project",
		Worktree:       true,
		WorktreeRepo:   "/tmp/project",
		WorktreeBranch: "wt/download",
		BotID:          "bot-1",
		BotName:        "助手",
		ModelConfigID:  "model",
		ModelValue:     "gpt-5.2",
		AcpSessionID:   "acp-parent",
		CreatedAt:      1000,
		UpdatedAt:      1000,
		Status:         "idle",
		Preview:        "第三轮未完成",
	}
	h.store.create(m)
	h.store.append(m.ID,
		Event{"type": "user_message", "id": "u1", "agentId": m.AgentID, "agentName": m.AgentName, "blocks": []Block{{"type": "text", "text": "第一轮问题"}}, "t": 1},
		Event{"type": "message_delta", "text": "第一轮回答", "t": 2},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 3},
		Event{"type": "user_message", "id": "u2", "agentId": m.AgentID, "agentName": m.AgentName, "blocks": []Block{{"type": "text", "text": "第二轮问题"}}, "t": 4},
		Event{"type": "permission_request", "requestId": "p1", "options": []any{map[string]any{"optionId": "allow"}}, "t": 5},
		Event{"type": "permission_resolved", "requestId": "p1", "optionId": "allow", "t": 6},
		Event{"type": "message_delta", "text": "第二轮回答", "t": 7},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 8},
		Event{"type": "user_message", "id": "u3", "blocks": []Block{{"type": "text", "text": "第三轮未完成"}}, "t": 9},
		Event{"type": "message_delta", "text": "流式中", "t": 10},
	)
	return m
}

func eventTypes(events []Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		t, _ := e["type"].(string)
		out = append(out, t)
	}
	return out
}

func TestForkConversationCopiesUpToTurnAndLeavesParentUntouched(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)
	h.store.flush()
	parentPath := h.store.path(parent.ID)
	before, err := os.ReadFile(parentPath)
	if err != nil {
		t.Fatal(err)
	}

	child, err := h.forkConversation(parent.ID, "u2")
	if err != nil {
		t.Fatal(err)
	}
	if child.ID == "" || child.ID == parent.ID {
		t.Fatalf("fork id = %q", child.ID)
	}
	if child.ForkedFrom != parent.ID || child.ForkedFromTurnID != "u2" {
		t.Fatalf("fork origin = %q/%q", child.ForkedFrom, child.ForkedFromTurnID)
	}
	if !child.PendingFork || child.AcpSessionID != "" || child.Status != "idle" || child.Pending != 0 {
		t.Fatalf("child session state not reset: %+v", child)
	}
	if child.AgentID != parent.AgentID || child.AgentName != parent.AgentName || child.Cwd != parent.Cwd {
		t.Fatalf("agent/cwd not inherited: %+v", child)
	}
	if !child.Worktree || child.WorktreeRepo != parent.WorktreeRepo || child.WorktreeBranch != parent.WorktreeBranch {
		t.Fatalf("worktree not inherited: %+v", child)
	}
	if child.BotID != parent.BotID || child.ModelConfigID != parent.ModelConfigID || child.ModelValue != parent.ModelValue {
		t.Fatalf("bot/model not inherited: %+v", child)
	}
	if child.Title != parent.Title {
		t.Fatalf("title = %q, want %q", child.Title, parent.Title)
	}
	if child.Preview != "第二轮问题" {
		t.Fatalf("preview = %q, want the copied turn's prompt", child.Preview)
	}

	events := h.store.transcript(child.ID)
	if got := eventTypes(events); len(got) == 0 || got[len(got)-1] != "turn_end" {
		t.Fatalf("child transcript does not stop at the turn end: %v", got)
	}
	for _, e := range events {
		if e["type"] == "user_message" && e["id"] == "u3" {
			t.Fatal("child copied a turn after the fork boundary")
		}
	}
	if len(events) != 7 {
		t.Fatalf("child copied %d events, want 7 (%v)", len(events), eventTypes(events))
	}

	h.store.flush()
	after, err := os.ReadFile(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("parent transcript file changed during fork")
	}
	rawChild, err := os.ReadFile(h.store.path(child.ID))
	if err != nil {
		t.Fatal(err)
	}
	var persisted []Event
	if err := json.Unmarshal(rawChild, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted) != len(events) {
		t.Fatalf("persisted child has %d events, want %d", len(persisted), len(events))
	}

	// The fork link must survive a restart.
	reopened, err := openStore(h.opts.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.flush)
	m, ok := reopened.meta(child.ID)
	if !ok || m.ForkedFrom != parent.ID || m.ForkedFromTurnID != "u2" {
		t.Fatalf("fork origin lost after reload: %+v (ok=%v)", m, ok)
	}
}

func TestForkPreviewNeverInheritsTheParentTail(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	m := Meta{
		ID: "parent2", Title: "对话", AgentID: "codebuddy", AgentName: "CodeBuddy",
		Status: "idle", Preview: "父会话最后一轮的提问",
	}
	h.store.create(m)
	// A turn whose blocks carry nothing displayable leaves no preview of its
	// own; the child must then show none instead of the parent's later prompt.
	h.store.append(m.ID,
		Event{"type": "user_message", "id": "u1", "blocks": []Block{{"type": "audio", "data": "x"}}, "t": 1},
		Event{"type": "message_delta", "text": "第一轮回答", "t": 2},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 3},
		Event{"type": "user_message", "id": "u2", "blocks": []Block{{"type": "text", "text": "后面的回合"}}, "t": 4},
		Event{"type": "message_delta", "text": "第二轮回答", "t": 5},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 6},
	)
	child, err := h.forkConversation(m.ID, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if child.Preview != "" {
		t.Fatalf("fork preview = %q, want it cleared instead of the parent's tail", child.Preview)
	}
}

func TestForkConversationCanCutAtAnEarlierTurn(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)

	child, err := h.forkConversation(parent.ID, "u1")
	if err != nil {
		t.Fatal(err)
	}
	got := eventTypes(h.store.transcript(child.ID))
	if len(got) != 3 || got[len(got)-1] != "turn_end" {
		t.Fatalf("first-turn fork events = %v", got)
	}
	if child.ForkedFromTurnID != "u1" {
		t.Fatalf("ForkedFromTurnID = %q", child.ForkedFromTurnID)
	}
}

func TestForkConversationEmptyTurnIDUsesLatestFinishedTurn(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)

	// The latest turn is still streaming, so "latest" must resolve to the last
	// turn that actually finished rather than erroring out.
	child, err := h.forkConversation(parent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if child.ForkedFromTurnID != "u2" {
		t.Fatalf("ForkedFromTurnID = %q, want u2", child.ForkedFromTurnID)
	}
	got := eventTypes(h.store.transcript(child.ID))
	if len(got) != 7 || got[len(got)-1] != "turn_end" {
		t.Fatalf("latest-turn fork events = %v", got)
	}
}

func TestForkConversationRejectsIncompleteTurns(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)
	if _, err := h.forkConversation(parent.ID, "u3"); err == nil {
		t.Fatal("streaming turn should not be forkable")
	}
	if _, err := h.forkConversation(parent.ID, "missing"); err == nil {
		t.Fatal("unknown turn should not be forkable")
	}
	if _, err := h.forkConversation("missing", "u1"); err == nil {
		t.Fatal("unknown conversation should not be forkable")
	}

	h.lives[parent.ID] = &live{state: LiveState{Status: "running"}, pending: map[string]bool{}}
	if _, err := h.forkConversation(parent.ID, "u1"); err == nil {
		t.Fatal("conversation with a running turn should not fork")
	}
}

func TestForkConversationRejectsUnansweredPermission(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	m := Meta{ID: "pending", Title: "待确认", AgentID: "codebuddy", AgentName: "CodeBuddy", Status: "idle"}
	h.store.create(m)
	h.store.append(m.ID,
		Event{"type": "user_message", "id": "u1", "blocks": []Block{{"type": "text", "text": "删掉文件"}}, "t": 1},
		Event{"type": "permission_request", "requestId": "p1", "t": 2},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 3},
	)
	if _, err := h.forkConversation(m.ID, "u1"); err == nil || !strings.Contains(err.Error(), "权限") {
		t.Fatalf("unanswered permission should block fork, got %v", err)
	}
}

func TestForkConversationTwiceCreatesIndependentChildren(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)

	first, err := h.forkConversation(parent.ID, "u2")
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.forkConversation(parent.ID, "u2")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatal("two forks returned the same conversation id")
	}
	if len(h.store.transcript(first.ID)) != len(h.store.transcript(second.ID)) {
		t.Fatal("forks of the same turn should have the same length")
	}
	if len(h.store.list()) != 3 {
		t.Fatalf("store has %d conversations, want 3", len(h.store.list()))
	}
	if got, _ := h.store.meta(parent.ID); got.Title != parent.Title || got.AcpSessionID != parent.AcpSessionID {
		t.Fatalf("parent meta changed: %+v", got)
	}
}

func TestInjectForkContextIfNeeded(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	parent := seedForkParent(t, h)
	child, err := h.forkConversation(parent.ID, "u1")
	if err != nil {
		t.Fatal(err)
	}

	blocks, used := h.injectForkContextIfNeeded(child, []Block{{"type": "text", "text": "继续做第二轮"}})
	if !used {
		t.Fatal("fork context was not injected")
	}
	text, _ := blocks[0]["text"].(string)
	if !strings.HasPrefix(text, forkContextOpenTag) || !strings.Contains(text, "第一轮问题") || !strings.HasSuffix(text, "继续做第二轮") {
		t.Fatalf("unexpected injected prompt:\n%s", text)
	}
	cleaned := stripInjectedBlocks(blocks)
	if len(cleaned) != 1 || cleaned[0]["text"] != "继续做第二轮" {
		t.Fatalf("retry would resend the fork context: %#v", cleaned)
	}

	child.PendingFork = false
	if _, used := h.injectForkContextIfNeeded(child, []Block{{"type": "text", "text": "下一轮"}}); used {
		t.Fatal("fork context injected after the first prompt")
	}
}

func TestForkConversationRejectsTurnWithoutOutput(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	m := Meta{ID: "failed", Title: "失败的回合", AgentID: "pi", AgentName: "Pi", Status: "idle"}
	h.store.create(m)
	// The shape of a failed pi run: end_turn, no output, only a warning notice.
	h.store.append(m.ID,
		Event{"type": "user_message", "id": "u1", "blocks": []Block{{"type": "text", "text": "跑一下"}}, "t": 1},
		Event{"type": "turn_end", "stopReason": "end_turn", "error": "Connection error.: bad port", "t": 2},
		Event{"type": "user_message", "id": "u2", "blocks": []Block{{"type": "text", "text": "再试一次"}}, "t": 3},
		Event{"type": "notice", "level": "warn", "text": "Pi 本次回合失败了（end_turn）：Connection error.: bad port", "t": 4},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 5},
	)
	if _, err := h.forkConversation(m.ID, "u2"); err == nil || !strings.Contains(err.Error(), "没有产生任何内容") {
		t.Fatalf("turn without output should not be forkable, got %v", err)
	}
}

func TestForkConversationRejectsTurnWithANewerPendingPrompt(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	m := Meta{ID: "interleaved", Title: "并发发送", AgentID: "codebuddy", AgentName: "CodeBuddy", Status: "idle"}
	h.store.create(m)
	// A second prompt accepted while the first turn was still running: copying
	// u1 here would leave u2 in the child without an answer or a turn_end.
	h.store.append(m.ID,
		Event{"type": "user_message", "id": "u1", "blocks": []Block{{"type": "text", "text": "第一轮"}}, "t": 1},
		Event{"type": "message_delta", "text": "第一轮回答", "t": 2},
		Event{"type": "user_message", "id": "u2", "blocks": []Block{{"type": "text", "text": "插队的一轮"}}, "t": 3},
		Event{"type": "turn_end", "stopReason": "end_turn", "t": 4},
	)
	if _, err := h.forkConversation(m.ID, "u1"); err == nil || !strings.Contains(err.Error(), "还有消息正在处理") {
		t.Fatalf("interleaved prompt should block the fork, got %v", err)
	}
}
