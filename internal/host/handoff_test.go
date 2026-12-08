package host

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestBuildHandoffContextIncludesTurnsToolsAndErrors(t *testing.T) {
	events := []Event{
		{
			"type":      "user_message",
			"id":        "u1",
			"agentId":   "codebuddy",
			"agentName": "CodeBuddy",
			"blocks":    []Block{{"type": "text", "text": "优化 Windows 下的下载功能"}},
		},
		{
			"type": "tool_call",
			"toolCall": map[string]any{
				"toolCallId": "tc1",
				"title":      "Edit updater_core.go",
				"locations":  []any{map[string]any{"path": "internal/host/updater_core.go"}},
			},
		},
		{
			"type": "message_delta",
			"text": "已经把超时调整为 30 分钟并加上流式日志。",
		},
		{
			"type":       "turn_end",
			"stopReason": "end_turn",
		},
		{
			"type":      "user_message",
			"id":        "u2",
			"agentId":   "codebuddy",
			"agentName": "CodeBuddy",
			"blocks":    []any{map[string]any{"type": "text", "text": "继续收尾"}},
		},
		{
			"type":       "turn_end",
			"stopReason": "error",
			"error":      "Quota exceeded: 429",
		},
	}

	got := buildHandoffContext(events)
	for _, want := range []string{
		"优化 Windows 下的下载功能",
		"助手（CodeBuddy）",
		"Edit updater_core.go (internal/host/updater_core.go)",
		"已经把超时调整为 30 分钟并加上流式日志。",
		"继续收尾",
		"Quota exceeded: 429",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("handoff context missing %q:\n%s", want, got)
		}
	}
}

func TestStripHandoffBlocksPreventsNesting(t *testing.T) {
	blocks := []Block{
		{"type": "text", "text": "<handoff-context>\nold summary\n</handoff-context>\n\n继续任务"},
		{"type": "image", "data": "abc", "mimeType": "image/png"},
	}
	cleaned := stripInjectedBlocks(blocks)
	if len(cleaned) != 2 {
		t.Fatalf("len(cleaned) = %d, want 2", len(cleaned))
	}
	if cleaned[0]["text"] != "继续任务" {
		t.Fatalf("cleaned text = %q, want %q", cleaned[0]["text"], "继续任务")
	}
}

func TestStripInjectedBlocksAlsoStripsForkContext(t *testing.T) {
	blocks := []Block{
		{"type": "text", "text": "<fork-context>\nold summary\n</fork-context>\n\n继续任务"},
	}
	cleaned := stripInjectedBlocks(blocks)
	if len(cleaned) != 1 || cleaned[0]["text"] != "继续任务" {
		t.Fatalf("fork context not stripped: %#v", cleaned)
	}
	if got := stripDisplayContext("<fork-context>\nold\n</fork-context>\n\n真正的标题"); got != "真正的标题" {
		t.Fatalf("stripDisplayContext = %q", got)
	}
}

func TestSwitchAgentLifecycleAndGuards(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.flush)

	// Use the current test executable via CustomAgents so target.Available is true
	// on every OS without spawning a real sidecar.
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := &Host{
		opts:      Options{DataDir: dir, CacheDir: dir, Push: func(Push) {}},
		store:     st,
		presets:   []preset{},
		envLoaded: true,
		env:       []string{},
		lives:     map[string]*live{},
		installs:  map[string]context.CancelFunc{},
		settings: Settings{
			CustomAgents: []CustomAgent{
				{ID: "agent-a", Name: "Agent A", Command: bin},
				{ID: "agent-b", Name: "Agent B", Command: bin},
			},
		},
	}

	st.create(Meta{
		ID:           "c1",
		Title:        "test",
		AgentID:      "agent-a",
		AgentName:    "Agent A",
		AcpSessionID: "sess-a",
		Cwd:          dir,
		CreatedAt:    1,
		UpdatedAt:    1,
	})
	st.append("c1",
		Event{"type": "user_message", "id": "u1", "agentId": "agent-a", "agentName": "Agent A", "blocks": []Block{{"type": "text", "text": "hello"}}},
		Event{"type": "message_delta", "text": "hi from A"},
		Event{"type": "turn_end", "stopReason": "end_turn"},
	)

	// Running turn must block switching.
	h.lives["c1"] = &live{state: LiveState{Status: "running"}}
	if _, err := h.switchAgent(context.Background(), "c1", "agent-b", "model", "m2"); err == nil {
		t.Fatal("expected error while conversation is running")
	}
	delete(h.lives, "c1")

	// Normal switch updates meta, clears AcpSessionID, marks PendingHandoff, emits notice.
	updated, err := h.switchAgent(context.Background(), "c1", "agent-b", "model", "m2")
	if err != nil {
		t.Fatalf("switchAgent failed: %v", err)
	}
	if updated.AgentID != "agent-b" || updated.AgentName != "Agent B" {
		t.Fatalf("agent = %s (%s), want agent-b (Agent B)", updated.AgentID, updated.AgentName)
	}
	if updated.AcpSessionID != "" {
		t.Fatalf("expected AcpSessionID to reset, got %q", updated.AcpSessionID)
	}
	if updated.ModelConfigID != "model" || updated.ModelValue != "m2" {
		t.Fatalf("model = %s/%s, want model/m2", updated.ModelConfigID, updated.ModelValue)
	}
	if !updated.PendingHandoff {
		t.Fatal("expected PendingHandoff=true when history exists")
	}

	// A pending fork context is superseded by the handoff summary: injecting
	// both would duplicate the transcript on the next prompt.
	st.update("c1", func(m *Meta) { m.PendingFork = true })
	reswitched, err := h.switchAgent(context.Background(), "c1", "agent-a", "", "")
	if err != nil {
		t.Fatalf("switchAgent back failed: %v", err)
	}
	if reswitched.PendingFork {
		t.Fatal("expected PendingFork to be cleared when switching agent")
	}
	if !reswitched.PendingHandoff {
		t.Fatal("expected PendingHandoff to stay set when switching agent")
	}

	tr := st.transcript("c1")
	last := tr[len(tr)-1]
	if last["type"] != "notice" || !strings.Contains(last["text"].(string), "已切换供应商") {
		t.Fatalf("expected switch notice, got %v", last)
	}

	injected, used := h.injectHandoffContextIfNeeded(updated, []Block{{"type": "text", "text": "继续"}})
	if !used {
		t.Fatal("expected handoff context to be injected")
	}
	gotText, _ := injected[0]["text"].(string)
	if !strings.HasPrefix(gotText, handoffContextOpenTag) || !strings.Contains(gotText, "hi from A") || !strings.HasSuffix(gotText, "继续") {
		t.Fatalf("unexpected injected prompt:\n%s", gotText)
	}

	// Bot conversations stay locked.
	st.create(Meta{ID: "c-bot", Title: "bot", AgentID: "agent-a", AgentName: "Agent A", BotID: "bot-1", CreatedAt: 1, UpdatedAt: 1})
	if _, err := h.switchAgent(context.Background(), "c-bot", "agent-b", "", ""); err == nil {
		t.Fatal("expected bot conversation to reject agent switch")
	}
}
