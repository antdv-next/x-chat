package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func newTestSpaceHost(t *testing.T) (*Host, *API) {
	t.Helper()
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.flush)
	spSt, err := openSpaceStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spSt.flush)
	s := loadSettings(dir)
	s.Bots = []Bot{
		{ID: "bot-lead", Name: "架构师", Description: "负责架构拆解与最终把关", AgentID: "claude-code", Enabled: true},
		{ID: "bot-fe", Name: "前端", Description: "负责 Vue 与样式开发", AgentID: "codex", Enabled: true},
		{ID: "bot-fe-pro", Name: "前端架构师", Description: "负责前端工程与性能优化", AgentID: "codex", Enabled: true},
		{ID: "bot-qa", Name: "测试", Description: "负责单测与回归验收", AgentID: "codex", Enabled: true},
	}
	h := &Host{
		store:         st,
		spaces:        spSt,
		opts:          Options{DataDir: dir, CacheDir: dir, Push: func(Push) {}},
		settings:      s,
		envLoaded:     true,
		env:           os.Environ(),
		presets:       []preset{{ID: "claude-code", Name: "Claude Code"}, {ID: "codex", Name: "Codex"}},
		lives:         map[string]*live{},
		spaceRuntimes: map[string]*spaceRuntime{},
	}
	t.Cleanup(func() {
		h.stopSpaceRuns()
		h.Close()
	})
	return h, NewAPI(h)
}

func captureSpacePrompts(t *testing.T, h *Host) chan map[string]any {
	t.Helper()
	reader, writer := io.Pipe()
	sc := &sidecarProc{
		stdin:   writer,
		pending: map[int64]chan rpcResponse{},
		dead:    make(chan struct{}),
	}
	prompts := make(chan map[string]any, 16)
	go func() {
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			var f frame
			if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
				continue
			}
			var params map[string]any
			_ = json.Unmarshal(f.Params, &params)
			prompts <- params
			sc.mu.Lock()
			ch := sc.pending[f.ID]
			delete(sc.pending, f.ID)
			sc.mu.Unlock()
			if ch != nil {
				ch <- rpcResponse{Result: json.RawMessage(`{}`)}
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
	return prompts
}

func TestSpaceFilesInitAndRosterAutoSync(t *testing.T) {
	h, api := newTestSpaceHost(t)

	sp, err := api.CreateSpace(SpaceInput{
		Name:         "核心研发群",
		Description:  "推进 v2 新功能协作",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}

	files, err := api.GetSpaceFiles(sp.ID)
	if err != nil {
		t.Fatalf("GetSpaceFiles: %v", err)
	}
	if !strings.Contains(files.Soul, "核心研发群") {
		t.Fatalf("SOUL.md missing space name: %s", files.Soul)
	}
	if !strings.Contains(files.Memory, "共享长期记忆") {
		t.Fatalf("MEMORY.md missing default header: %s", files.Memory)
	}
	if !strings.Contains(files.Roster, "架构师") || !strings.Contains(files.Roster, "Lead") || !strings.Contains(files.Roster, "前端") {
		t.Fatalf("ROSTER.md missing members: %s", files.Roster)
	}

	// User customizes SOUL.md and MEMORY.md
	if _, err := api.SaveSpaceFiles(sp.ID, "# 自定义群规\n严格 Code Review", "# 决策\n采用星型调度"); err != nil {
		t.Fatal(err)
	}

	// Update members + switch Lead -> ROSTER.md updates, SOUL.md & MEMORY.md untouched!
	updated, err := api.UpdateSpace(sp.ID, SpaceInput{
		Name:         "核心研发群",
		Description:  "推进 v2 新功能协作",
		LeadBotID:    "bot-qa",
		MemberBotIDs: []string{"bot-lead", "bot-qa"},
	})
	if err != nil {
		t.Fatalf("UpdateSpace: %v", err)
	}
	if updated.LeadBotID != "bot-qa" {
		t.Fatalf("expected lead bot-qa, got %s", updated.LeadBotID)
	}

	files2, err := api.GetSpaceFiles(sp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if files2.Soul != "# 自定义群规\n严格 Code Review" {
		t.Fatalf("SOUL.md was overwritten on member update: %q", files2.Soul)
	}
	if files2.Memory != "# 决策\n采用星型调度" {
		t.Fatalf("MEMORY.md was overwritten on member update: %q", files2.Memory)
	}
	if strings.Contains(files2.Roster, "bot-fe") || !strings.Contains(files2.Roster, "测试") || !strings.Contains(files2.Roster, "Lead") {
		t.Fatalf("ROSTER.md did not reflect member/lead update:\n%s", files2.Roster)
	}

	// Notice event should have been appended to transcript
	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	foundNotice := false
	for _, ev := range detail.Events {
		if ev["type"] == "notice" {
			txt, _ := ev["text"].(string)
			if strings.Contains(txt, "加入 @测试") && strings.Contains(txt, "移除 @前端") && strings.Contains(txt, "Lead 切换为 @测试") {
				foundNotice = true
			}
		}
	}
	if !foundNotice {
		t.Fatalf("expected membership change notice in events: %+v", detail.Events)
	}

	// Saving updated Bot description via SaveSettings refreshes ROSTER.md
	s := h.getSettings()
	for i := range s.Bots {
		if s.Bots[i].ID == "bot-qa" {
			s.Bots[i].Description = "专注自动化端到端测试"
		}
	}
	if _, err := api.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	files3, err := api.GetSpaceFiles(sp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files3.Roster, "专注自动化端到端测试") {
		t.Fatalf("ROSTER.md should sync after SaveSettings:\n%s", files3.Roster)
	}
}

func TestParseSpaceMentions(t *testing.T) {
	bots := []Bot{
		{ID: "bot-fe", Name: "前端"},
		{ID: "bot-fe-pro", Name: "前端架构师"},
		{ID: "bot-qa", Name: "QA"},
	}

	// Longest name wins over shorter prefix
	got := parseSpaceMentions("请 @前端架构师 和 @QA 看一下这个问题，联系 dev@qa.com 忽略", bots)
	if len(got) != 2 || got[0].BotID != "bot-fe-pro" || got[1].BotID != "bot-qa" {
		t.Fatalf("unexpected mentions: %+v", got)
	}

	// Shorter name still works when matched cleanly
	got2 := parseSpaceMentions("@前端 改下样式", bots)
	if len(got2) != 1 || got2[0].BotID != "bot-fe" {
		t.Fatalf("unexpected mentions2: %+v", got2)
	}

	// No mentions -> nil
	if got3 := parseSpaceMentions("大家觉得这个方案怎么样？", bots); len(got3) != 0 {
		t.Fatalf("expected no mentions, got %+v", got3)
	}
}

func TestLowerSpaceTextOffsets(t *testing.T) {
	for _, text := range []string{
		"@超管 请看",
		"Ⱥİ mixed CASE @超管",
		"坏字节 \xff @超管",
	} {
		lower, offsets := lowerSpaceText(text)
		if want := strings.ToLower(text); lower != want {
			t.Fatalf("lowerSpaceText(%q) = %q, want %q", text, lower, want)
		}
		if len(offsets) != len(lower)+1 {
			t.Fatalf("lowerSpaceText(%q) returned %d offsets for %d lower bytes", text, len(offsets), len(lower))
		}
		for i, off := range offsets {
			if off < 0 || off > len(text) || (off < len(text) && !utf8.RuneStart(text[off])) {
				t.Fatalf("lowerSpaceText(%q) offset %d = %d is not a rune start in the original text", text, i, off)
			}
		}
	}
}

func TestSpaceMentionsLeader(t *testing.T) {
	h, _ := newTestSpaceHost(t)

	dedicated := Space{
		ID:            "sp-dedicated",
		LeaderMode:    "agent",
		LeaderName:    "超管",
		LeaderAgentID: "claude-code",
		MemberBotIDs:  []string{"bot-fe"},
	}
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"@超管 请看一下", true},
		{"@__leader__ 请看一下", true},
		{"```\n@超管\n```", false},
		{"~~~\n@超管\n~~~", false},
		{"```\n@超管", false},
		{"`@超管`", false},
		{"> @超管 请看一下", false},
		{"```\n@超管\n```\n@超管 请看一下", true},
		{"联系 dev@超管.com", false},
		{"x@超管", false},
		{"@超管x", false},
		{"@超管-name", false},
		{"@前端 请看一下", false},
	} {
		if got := h.spaceMentionsLeader(dedicated, tc.text); got != tc.want {
			t.Fatalf("spaceMentionsLeader(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}

	botLed := Space{
		ID:           "sp-bot-led",
		LeaderMode:   "bot",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"@架构师 请汇总", true},
		{"@bot-lead 请汇总", true},
		{"@前端 请继续", false},
	} {
		if got := h.spaceMentionsLeader(botLed, tc.text); got != tc.want {
			t.Fatalf("spaceMentionsLeader(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestTruncateSpaceMentionReportUnicode(t *testing.T) {
	h, _ := newTestSpaceHost(t)
	sp := Space{ID: "sp-1", LeaderMode: "agent", LeaderName: "超管", LeaderAgentID: "claude-code", MemberBotIDs: []string{"bot-fe"}}

	for _, tc := range []struct {
		name string
		text string
	}{
		{
			name: "mention at end keeps raw quoted noise",
			text: "> @超管 这是引用\n" + strings.Repeat("前🙂", 1200) + "\n@超管 请处理",
		},
		{
			name: "mention before long tail",
			text: strings.Repeat("前🙂", 1200) + "@超管 请处理" + strings.Repeat("后🙂", 1600),
		},
		{
			name: "runes that grow when lower-cased",
			text: strings.Repeat("Ⱥ", 2100) + " @超管 请看",
		},
		{
			name: "runes that shrink when lower-cased",
			text: strings.Repeat("İ", 2100) + " @超管 请看",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end, ok := h.spaceLeaderMentionRange(sp, tc.text)
			if !ok {
				t.Fatal("expected a real Leader mention outside noise")
			}
			if got := tc.text[start:end]; got != "@超管" {
				t.Fatalf("mention range [%d:%d] points at %q, want %q", start, end, got, "@超管")
			}
			got := truncateSpaceMentionReport(tc.text, start, end, 2000)
			if !utf8.ValidString(got) {
				t.Fatal("truncated report is not valid UTF-8")
			}
			if n := utf8.RuneCountInString(got); n > 2000 {
				t.Fatalf("truncated report has %d runes, want <= 2000", n)
			}
			if !strings.Contains(got, "@超管") {
				t.Fatalf("truncated report lost the Leader mention: %q", got)
			}
			if tc.name == "mention at end keeps raw quoted noise" && !strings.Contains(got, "> @超管 这是引用") {
				t.Fatal("report should retain raw quoted text even though it is ignored for mention detection")
			}
		})
	}
}

func TestSpaceMemberMentionGuidance(t *testing.T) {
	sp := Space{ID: "sp-1", Name: "研发群", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead", "bot-fe"}}
	bot := Bot{ID: "bot-fe", Name: "前端"}
	sf := SpaceFiles{MemoryPath: "/tmp/spaces/sp-1/MEMORY.md"}
	bf := BotFiles{MemoryPath: "/tmp/bots/bot-fe/MEMORY.md"}

	rules := spaceRulesText(sp, sf, bf, false, false)
	if !strings.Contains(rules, "@<Leader名称>") || !strings.Contains(rules, "只是提到超管时不要加 @") {
		t.Fatalf("member rules missing explicit mention guidance:\n%s", rules)
	}

	hashes := computeSpacePromptHashes(sp, sf, bf, false, false)
	prompt := buildSpaceMemberPrompt(sp, bot, sf, bf, SpaceMemberState{}, hashes, true, "", "member_mention", "请处理汇报")
	if !strings.Contains(prompt, "非必要不要重新派发") {
		t.Fatalf("member-mention prompt missing direct-task guidance:\n%s", prompt)
	}
}

func TestParseAndStripSpaceDispatches(t *testing.T) {
	sp := Space{
		ID:           "sp-1",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe", "bot-qa"},
	}
	bots := []Bot{
		{ID: "bot-lead", Name: "架构师"},
		{ID: "bot-fe", Name: "前端"},
		{ID: "bot-qa", Name: "测试"},
	}

	reply := "我来拆分一下任务，分别交给前端和测试处理。\n\n<dispatch>\n```json\n[\n  {\"to\": \"bot-fe\", \"task\": \"实现导航切换\"},\n  {\"to\": \"测试\", \"task\": \"补充回归测试\"},\n  {\"to\": \"bot-lead\", \"task\": \"不应该派给自己\"},\n  {\"to\": \"不存在的成员\", \"task\": \"目标无效应被记录\"}\n]\n```\n</dispatch>"
	dispatches, diag := parseSpaceDispatches(reply, sp, bots)
	if len(dispatches) != 2 {
		t.Fatalf("expected 2 valid dispatches, got %+v", dispatches)
	}
	if dispatches[0].To != "bot-fe" || dispatches[1].To != "bot-qa" {
		t.Fatalf("unexpected dispatch targets: %+v", dispatches)
	}
	if diag.blocks != 1 || len(diag.invalidTargets) != 1 || diag.invalidTargets[0] != "不存在的成员" {
		t.Fatalf("unexpected dispatch diag: %+v", diag)
	}
	cleaned := stripSpaceDispatchBlocks(reply)
	if strings.Contains(cleaned, "<dispatch>") || !strings.Contains(cleaned, "我来拆分一下任务") {
		t.Fatalf("stripSpaceDispatchBlocks unexpected result: %q", cleaned)
	}
}

func TestParseSpaceDispatchesWithoutClosingTag(t *testing.T) {
	sp := Space{
		ID:           "sp-1",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	bots := []Bot{
		{ID: "bot-lead", Name: "架构师"},
		{ID: "bot-fe", Name: "前端"},
	}

	tests := []struct {
		name  string
		reply string
	}{
		{
			name:  "array payload",
			reply: "派发任务\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"修改样式\"}]",
		},
		{
			name:  "single object payload",
			reply: "派发任务\n<dispatch>\n{\"to\": \"bot-fe\", \"task\": \"修改样式\"}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dispatches, diag := parseSpaceDispatches(tt.reply, sp, bots)
			if len(dispatches) != 1 || dispatches[0].To != "bot-fe" || dispatches[0].Task != "修改样式" {
				t.Fatalf("expected recovered dispatch, got %+v", dispatches)
			}
			if diag.blocks != 1 || diag.unclosedBlocks != 1 || diag.malformedBlocks != 0 {
				t.Fatalf("unexpected dispatch diag: %+v", diag)
			}
			cleaned := stripSpaceDispatchBlocks(tt.reply)
			if strings.Contains(cleaned, "<dispatch>") || !strings.Contains(cleaned, "派发任务") {
				t.Fatalf("stripSpaceDispatchBlocks unexpected result: %q", cleaned)
			}
		})
	}
}

func TestParseSpaceDispatchesMalformedWithoutClosingTag(t *testing.T) {
	sp := Space{
		ID:           "sp-1",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	bots := []Bot{
		{ID: "bot-lead", Name: "架构师"},
		{ID: "bot-fe", Name: "前端"},
	}
	reply := "派发任务\n<dispatch>\n[{\"to\": \"前端\", \"task\":"

	dispatches, diag := parseSpaceDispatches(reply, sp, bots)
	if len(dispatches) != 0 {
		t.Fatalf("expected no dispatches from malformed payload, got %+v", dispatches)
	}
	if diag.blocks != 1 || diag.unclosedBlocks != 1 || diag.malformedBlocks != 1 {
		t.Fatalf("unexpected dispatch diag: %+v", diag)
	}
	if cleaned := stripSpaceDispatchBlocks(reply); strings.Contains(cleaned, "<dispatch>") {
		t.Fatalf("stripSpaceDispatchBlocks left malformed block: %q", cleaned)
	}
}

func TestParseSpaceDispatchesIgnoresProseMention(t *testing.T) {
	sp := Space{
		ID:           "sp-1",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	bots := []Bot{
		{ID: "bot-lead", Name: "架构师"},
		{ID: "bot-fe", Name: "前端"},
	}

	t.Run("mention without payload", func(t *testing.T) {
		reply := "需求还不明确，先不输出 `<dispatch>`。\n@你 请确认：1. 风格 A  2. 风格 B"
		dispatches, diag := parseSpaceDispatches(reply, sp, bots)
		if len(dispatches) != 0 {
			t.Fatalf("expected no dispatches, got %+v", dispatches)
		}
		if diag.blocks != 0 || diag.unclosedBlocks != 0 || diag.malformedBlocks != 0 {
			t.Fatalf("unexpected dispatch diag: %+v", diag)
		}
		if cleaned := stripSpaceDispatchBlocks(reply); cleaned != reply {
			t.Fatalf("stripSpaceDispatchBlocks dropped prose: %q", cleaned)
		}
	})

	t.Run("mention before a real block", func(t *testing.T) {
		reply := "先不输出 `<dispatch>`，等确认后再派发。\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"修改样式\"}]\n</dispatch>"
		dispatches, diag := parseSpaceDispatches(reply, sp, bots)
		if len(dispatches) != 1 || dispatches[0].To != "bot-fe" {
			t.Fatalf("expected one dispatch, got %+v", dispatches)
		}
		if diag.blocks != 1 || diag.unclosedBlocks != 0 || diag.malformedBlocks != 0 {
			t.Fatalf("unexpected dispatch diag: %+v", diag)
		}
		cleaned := stripSpaceDispatchBlocks(reply)
		if !strings.Contains(cleaned, "先不输出 `<dispatch>`，等确认后再派发。") {
			t.Fatalf("stripSpaceDispatchBlocks dropped prose: %q", cleaned)
		}
		if strings.Contains(cleaned, "修改样式") {
			t.Fatalf("stripSpaceDispatchBlocks left the real block: %q", cleaned)
		}
	})
}

func TestSpaceDispatchEdgeCases(t *testing.T) {
	sp := Space{
		ID:           "sp-1",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	}
	bots := []Bot{
		{ID: "bot-lead", Name: "架构师"},
		{ID: "bot-fe", Name: "前端"},
	}

	cases := []struct {
		name          string
		reply         string
		wantTasks     []string
		wantBlocks    int
		wantUnclosed  int
		wantMalformed int
		wantCleaned   string
	}{
		{
			name:        "literal open tag inside task JSON",
			reply:       "派发\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"参考 <dispatch> 协议\"}]\n</dispatch>",
			wantTasks:   []string{"参考 <dispatch> 协议"},
			wantBlocks:  1,
			wantCleaned: "派发",
		},
		{
			name:        "literal close tag inside task JSON",
			reply:       "<dispatch>\n[{\"to\": \"前端\", \"task\": \"先写 </dispatch> 再继续\"}]\n</dispatch>",
			wantTasks:   []string{"先写 </dispatch> 再继续"},
			wantBlocks:  1,
			wantCleaned: "",
		},
		{
			name:         "valid JSON followed by prose, missing close",
			reply:        "派发\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\n以上是本次派发，等大家确认。",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发\n以上是本次派发，等大家确认。",
		},
		{
			name:         "back-to-back unclosed blocks",
			reply:        "<dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"B\"}]",
			wantTasks:    []string{"A", "B"},
			wantBlocks:   2,
			wantUnclosed: 2,
			wantCleaned:  "",
		},
		{
			name:         "unclosed fenced block followed by prose",
			reply:        "派发\n<dispatch>\n```json\n[{\"to\": \"前端\", \"task\": \"A\"}]\n```\n以上是本次派发。",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发\n以上是本次派发。",
		},
		{
			name:        "JSON-looking prose mention before a real block",
			reply:       "先不输出 <dispatch>{\"to\":\"xxx\"}，等确认。\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"B\"}]\n</dispatch>",
			wantTasks:   []string{"B"},
			wantBlocks:  1,
			wantCleaned: "先不输出 <dispatch>{\"to\":\"xxx\"}，等确认。",
		},
		{
			name:        "inline JSON example followed by prose stays prose",
			reply:       "不要输出 <dispatch>{\"to\":\"前端\",\"task\":\"示例\"} 而是直接回复",
			wantCleaned: "不要输出 <dispatch>{\"to\":\"前端\",\"task\":\"示例\"} 而是直接回复",
		},
		{
			name:         "inline unclosed JSON with nothing after is recovered",
			reply:        "现在派发：<dispatch>[{\"to\": \"前端\", \"task\": \"A\"}]",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "现在派发：",
		},
		{
			name:         "indented unclosed block followed by prose",
			reply:        "派发\n  <dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\n以上。",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发\n  以上。",
		},
		{
			name:          "extra content inside a closed block is malformed",
			reply:         "派发\n<dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\n备注\n</dispatch>\n完成",
			wantBlocks:    1,
			wantMalformed: 1,
			wantCleaned:   "派发\n\n完成",
		},
		{
			name:        "inline truncated block stays prose",
			reply:       "不要输出 <dispatch>{\"to\": \"前端\", \"task\": \"示例\" 而是直接回复",
			wantCleaned: "不要输出 <dispatch>{\"to\": \"前端\", \"task\": \"示例\" 而是直接回复",
		},
		{
			name:         "inline unclosed JSON with ideographic space only after",
			reply:        "派发：<dispatch>[{\"to\": \"前端\", \"task\": \"A\"}]\u3000",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发：",
		},
		{
			name:         "inline unclosed JSON with no-break space only after",
			reply:        "派发：<dispatch>[{\"to\": \"前端\", \"task\": \"A\"}]\u00a0",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发：",
		},
		{
			name:        "ideographic space before closing tag",
			reply:       "<dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\u3000</dispatch>",
			wantTasks:   []string{"A"},
			wantBlocks:  1,
			wantCleaned: "",
		},
		{
			name:         "ideographic-space indented block followed by prose",
			reply:        "派发\n\u3000<dispatch>\n[{\"to\": \"前端\", \"task\": \"A\"}]\n以上。",
			wantTasks:    []string{"A"},
			wantBlocks:   1,
			wantUnclosed: 1,
			wantCleaned:  "派发\n\u3000以上。",
		},
		{
			name:        "uppercase tags",
			reply:       "<DISPATCH>[{\"to\": \"前端\", \"task\": \"A\"}]</DISPATCH>",
			wantTasks:   []string{"A"},
			wantBlocks:  1,
			wantCleaned: "",
		},
		{
			name:        "escaped quotes and braces in task JSON",
			reply:       "<dispatch>\n[{\"to\": \"前端\", \"task\": \"说 \\\"好\\\" 并且 {ok}\"}]\n</dispatch>",
			wantTasks:   []string{"说 \"好\" 并且 {ok}"},
			wantBlocks:  1,
			wantCleaned: "",
		},
		{
			name:          "malformed closed block",
			reply:         "派发\n<dispatch>oops</dispatch>\n完成",
			wantBlocks:    1,
			wantMalformed: 1,
			wantCleaned:   "派发\n\n完成",
		},
		{
			name:          "empty block",
			reply:         "<dispatch></dispatch>",
			wantBlocks:    1,
			wantMalformed: 1,
			wantCleaned:   "",
		},
		{
			name:        "two closed blocks",
			reply:       "<dispatch>[{\"to\": \"前端\", \"task\": \"A\"}]</dispatch>\n<dispatch>[{\"to\": \"前端\", \"task\": \"B\"}]</dispatch>",
			wantTasks:   []string{"A", "B"},
			wantBlocks:  2,
			wantCleaned: "",
		},
		{
			name:        "closed block with trailing prose mention",
			reply:       "<dispatch>[{\"to\": \"前端\", \"task\": \"A\"}]</dispatch>\n之后不要再输出 <dispatch>。",
			wantTasks:   []string{"A"},
			wantBlocks:  1,
			wantCleaned: "之后不要再输出 <dispatch>。",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dispatches, diag := parseSpaceDispatches(tc.reply, sp, bots)
			gotTasks := make([]string, 0, len(dispatches))
			for _, d := range dispatches {
				if d.To != "bot-fe" {
					t.Fatalf("unexpected dispatch target: %+v", dispatches)
				}
				gotTasks = append(gotTasks, d.Task)
			}
			if strings.Join(gotTasks, "|") != strings.Join(tc.wantTasks, "|") {
				t.Fatalf("tasks = %q, want %q", gotTasks, tc.wantTasks)
			}
			if diag.blocks != tc.wantBlocks || diag.unclosedBlocks != tc.wantUnclosed || diag.malformedBlocks != tc.wantMalformed {
				t.Fatalf("diag = {blocks:%d unclosed:%d malformed:%d}, want {%d %d %d}",
					diag.blocks, diag.unclosedBlocks, diag.malformedBlocks, tc.wantBlocks, tc.wantUnclosed, tc.wantMalformed)
			}
			cleaned := stripSpaceDispatchBlocks(tc.reply)
			if cleaned != tc.wantCleaned {
				t.Fatalf("cleaned = %q, want %q", cleaned, tc.wantCleaned)
			}
		})
	}
}

func TestLazyHashContextSyncInSpacePrompt(t *testing.T) {
	sp := Space{ID: "sp-1", Name: "研发群", LeadBotID: "bot-lead", MemberBotIDs: []string{"bot-lead", "bot-fe"}}
	lead := Bot{ID: "bot-lead", Name: "架构师"}
	sf := SpaceFiles{
		SpaceID:    "sp-1",
		Dir:        "/tmp/spaces/sp-1",
		Soul:       "# 群规 v1",
		Memory:     "# 记忆 v1",
		Roster:     "# 花名册 v1",
		MemoryPath: "/tmp/spaces/sp-1/MEMORY.md",
	}
	bf := BotFiles{
		BotID:      "bot-lead",
		Soul:       "# 个人 SOUL",
		Memory:     "# 个人 MEMORY",
		MemoryPath: "/tmp/bots/bot-lead/MEMORY.md",
	}
	h1 := computeSpacePromptHashes(sp, sf, bf, true, false)

	// 1. Fresh session gets full <space-context>
	p1 := buildSpaceMemberPrompt(sp, lead, sf, bf, SpaceMemberState{}, h1, true, "", "lead", "开始规划")
	if !strings.Contains(p1, "<space-context>") || !strings.Contains(p1, "# 群规 v1") || !strings.Contains(p1, "<dispatch>") {
		t.Fatalf("fresh prompt missing full context:\n%s", p1)
	}
	if !strings.Contains(p1, "严禁替用户做决定") {
		t.Fatalf("fresh leader prompt missing ask-don't-do rule:\n%s", p1)
	}

	// 2. Resumed session with unchanged hashes gets NO context re-injection
	ms := SpaceMemberState{
		BotID:        "bot-lead",
		SoulHash:     h1.soulHash,
		MemoryHash:   h1.memoryHash,
		RosterHash:   h1.rosterHash,
		BotFilesHash: h1.botFilesHash,
		RulesHash:    h1.rulesHash,
	}
	p2 := buildSpaceMemberPrompt(sp, lead, sf, bf, ms, h1, false, "[用户]: 补充需求", "lead", "下一步怎么做")
	if strings.Contains(p2, "<space-context>") || strings.Contains(p2, "<space-context-update>") {
		t.Fatalf("unchanged resumed prompt should not re-inject files:\n%s", p2)
	}
	if !strings.Contains(p2, "<space-recent-messages>") || !strings.Contains(p2, "下一步怎么做") {
		t.Fatalf("resumed prompt missing delta/instruction:\n%s", p2)
	}

	// 3. Resumed session after ROSTER.md changed injects ONLY ROSTER.md
	sf2 := sf
	sf2.Roster = "# 花名册 v2（新加入测试）"
	h2 := computeSpacePromptHashes(sp, sf2, bf, true, false)
	p3 := buildSpaceMemberPrompt(sp, lead, sf2, bf, ms, h2, false, "", "lead", "安排测试")
	if !strings.Contains(p3, "<space-context-update>") || !strings.Contains(p3, "新加入测试") {
		t.Fatalf("changed roster should be lazily injected:\n%s", p3)
	}
	if strings.Contains(p3, "# 群规 v1") || strings.Contains(p3, "# 记忆 v1") {
		t.Fatalf("unchanged SOUL/MEMORY should not be injected:\n%s", p3)
	}

	// 4. Resumed session whose stored RulesHash is stale (e.g. sessions created
	// before the rules existed) re-receives the rules via lazy sync
	msStale := ms
	msStale.RulesHash = ""
	p4 := buildSpaceMemberPrompt(sp, lead, sf, bf, msStale, h1, false, "", "lead", "安排测试")
	if !strings.Contains(p4, "协作与记忆规则已更新") || !strings.Contains(p4, "严禁替用户做决定") {
		t.Fatalf("stale rules hash should re-inject rules:\n%s", p4)
	}
}

func TestCompactSpaceEventIsolatesConcurrentRuns(t *testing.T) {
	var ev []Event
	ev = compactSpaceEvent(ev, Event{"type": "message_delta", "runId": "r1", "text": "hello ", "seq": int64(1)})
	ev = compactSpaceEvent(ev, Event{"type": "message_delta", "runId": "r2", "text": "world ", "seq": int64(2)})
	ev = compactSpaceEvent(ev, Event{"type": "message_delta", "runId": "r2", "text": "!", "seq": int64(3)})
	ev = compactSpaceEvent(ev, Event{"type": "message_delta", "runId": "r1", "text": "there", "seq": int64(4)})

	if len(ev) != 3 {
		t.Fatalf("expected 3 events (r1, r2-merged, r1), got %d: %+v", len(ev), ev)
	}
	if ev[0]["runId"] != "r1" || ev[0]["text"] != "hello " {
		t.Fatalf("unexpected ev[0]: %+v", ev[0])
	}
	if ev[1]["runId"] != "r2" || ev[1]["text"] != "world !" {
		t.Fatalf("unexpected ev[1]: %+v", ev[1])
	}
	if ev[2]["runId"] != "r1" || ev[2]["text"] != "there" {
		t.Fatalf("unexpected ev[2]: %+v", ev[2])
	}
}

func TestSpaceDedicatedLeaderAgentMode(t *testing.T) {
	_, api := newTestSpaceHost(t)

	// Create a space with a dedicated Leader Agent (even with 0 bots or with worker bots)
	sp, err := api.CreateSpace(SpaceInput{
		Name:          "架构攻坚空间",
		LeaderMode:    "agent",
		LeaderName:    "主控 Leader",
		LeaderAgentID: "claude-code",
		MemberBotIDs:  []string{"bot-fe", "bot-qa"},
	})
	if err != nil {
		t.Fatalf("CreateSpace dedicated leader: %v", err)
	}
	if sp.LeaderMode != "agent" || sp.LeaderAgentID != "claude-code" || sp.LeaderName != "主控 Leader" {
		t.Fatalf("unexpected dedicated leader space: %+v", sp)
	}

	files, err := api.GetSpaceFiles(sp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files.Roster, "主控 Leader") || !strings.Contains(files.Roster, "独立 Leader Agent") || !strings.Contains(files.Roster, "Claude Code") {
		t.Fatalf("ROSTER.md missing dedicated leader info:\n%s", files.Roster)
	}

	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Members) != 3 || detail.Members[0].BotID != spaceLeaderBotID || !detail.Members[0].IsLead || detail.Members[0].AgentID != "claude-code" {
		t.Fatalf("expected dedicated leader as first live member, got: %+v", detail.Members)
	}
}

func TestSpaceSessionMigrationAndIsolation(t *testing.T) {
	h, api := newTestSpaceHost(t)

	// Create a space, then simulate a legacy single-transcript space by
	// rewriting the store entry and dropping an old transcript.json on disk.
	sp, err := api.CreateSpace(SpaceInput{
		Name:         "迁移空间",
		LeaderMode:   "bot",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.spaces.remove(sp.ID)

	legacySpace := sp
	legacySpace.Dir = ""
	legacySpace.Sessions = nil
	legacySpace.ActiveSessionID = ""
	b, _ := json.Marshal([]*Space{&legacySpace})
	// Rebuild a realistic legacy layout: spaces_index.json + transcript.json.
	// (remove() wiped the space directory, so recreate it first.)
	if err := os.MkdirAll(sp.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexPath := h.spaces.dir + "/spaces_index.json"
	if err := os.WriteFile(indexPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	legacyTranscript := `[{"type":"user_message","id":"m1","blocks":[{"type":"text","text":"历史消息"}],"seq":1}]`
	if err := os.WriteFile(h.spaces.legacyTranscriptPath(sp.ID), []byte(legacyTranscript), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulate an app restart so the legacy index/transcript are reloaded.
	spSt2, err := openSpaceStore(h.opts.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	h.spaces = spSt2

	detail, err := api.OpenSpace(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Sessions) != 1 {
		t.Fatalf("expected 1 migrated session, got %+v", detail.Sessions)
	}
	if len(detail.Events) != 1 || detail.Events[0]["id"] != "m1" {
		t.Fatalf("legacy transcript not migrated: %+v", detail.Events)
	}
	migrated := detail.Session.ID
	if detail.Space.ActiveSessionID != migrated {
		t.Fatalf("active session id not set: %q vs %q", detail.Space.ActiveSessionID, migrated)
	}
	if _, err := os.Stat(h.spaces.legacyTranscriptPath(sp.ID)); !os.IsNotExist(err) {
		t.Fatalf("legacy transcript should have been renamed away")
	}

	// A second session starts empty and stays isolated from the first.
	sess2, err := api.NewSpaceSession(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := api.OpenSpace(sp.ID, sess2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d2.Events) != 0 {
		t.Fatalf("new session should be empty, got %+v", d2.Events)
	}
	if err := api.SendSpace(context.Background(), sp.ID, sess2.ID, []Block{{"type": "text", "text": "第二轮任务"}}); err != nil {
		t.Fatal(err)
	}
	d2b, _ := api.OpenSpace(sp.ID, sess2.ID)
	if len(d2b.Events) == 0 {
		t.Fatal("message not appended to session 2")
	}
	d1b, _ := api.OpenSpace(sp.ID, migrated)
	if len(d1b.Events) != 1 {
		t.Fatalf("session 1 transcript polluted: %+v", d1b.Events)
	}
	if d2b.Session.Name != "第二轮任务" {
		t.Fatalf("session not auto-named from first message: %q", d2b.Session.Name)
	}

	// The last remaining session cannot be deleted.
	if err := api.DeleteSpaceSession(sp.ID, migrated); err != nil {
		t.Fatalf("deleting one of two sessions should work: %v", err)
	}
	if err := api.DeleteSpaceSession(sp.ID, sess2.ID); err == nil {
		t.Fatal("deleting the last remaining session should be rejected")
	}
}

func TestSpaceWorkerMentionWakesLeader(t *testing.T) {
	h, api := newTestSpaceHost(t)
	sp, err := api.CreateSpace(SpaceInput{
		Name:          "成员提及测试",
		LeaderMode:    "agent",
		LeaderName:    "超管",
		LeaderAgentID: "claude-code",
		MemberBotIDs:  []string{"bot-fe"},
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}

	sessionID := sp.ActiveSessionID
	runKey := spaceRunKey(sp.ID, sessionID)
	output := "> @超管 这是引用\n" + strings.Repeat("组件细节🙂", 500) + "@超管 请更新共享记忆中的旧结论。"
	mentionStart, mentionEnd, ok := h.spaceLeaderMentionRange(sp, output)
	if !ok {
		t.Fatal("expected a real Leader mention outside quoted noise")
	}
	wantSnippet := truncateSpaceMentionReport(output, mentionStart, mentionEnd, 2000)
	if !utf8.ValidString(wantSnippet) || utf8.RuneCountInString(wantSnippet) > 2000 {
		t.Fatalf("invalid truncated worker report: valid=%v runes=%d", utf8.ValidString(wantSnippet), utf8.RuneCountInString(wantSnippet))
	}
	workerRun := &spaceRun{
		runID:     "run-worker",
		spaceID:   sp.ID,
		sessionID: sessionID,
		botID:     "bot-fe",
		botName:   "前端",
		source:    "mention",
		task:      "完成组件抽离",
		startedAt: now(),
	}
	workerRun.textBuf.WriteString(output)

	h.spaceMu.Lock()
	rt := h.spaceRuntimeLocked(runKey)
	rt.sessions["bot-fe"] = &spaceMemberSession{
		botID:     "bot-fe",
		status:    "running",
		pending:   map[string]bool{},
		activeRun: workerRun,
	}
	rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
		botID:        spaceLeaderBotID,
		status:       "ready",
		acpSessionID: "acp-leader",
		pending:      map[string]bool{},
	}
	h.spaceMu.Unlock()

	prompts := captureSpacePrompts(t, h)

	h.finishSpaceRun(sp.ID, sessionID, "bot-fe", Event{"type": "turn_end", "stopReason": "end_turn"})

	select {
	case params := <-prompts:
		if got, _ := params["key"].(string); got != spaceSessionKey(sp.ID, sessionID, spaceLeaderBotID) {
			t.Fatalf("prompt target = %q, want Leader session", got)
		}
		blocks, _ := params["blocks"].([]any)
		if len(blocks) == 0 {
			t.Fatal("Leader prompt has no blocks")
		}
		first, _ := blocks[0].(map[string]any)
		prompt, _ := first["text"].(string)
		if !strings.Contains(prompt, "成员在回复用户时 @ 了你") {
			t.Fatalf("Leader prompt missing member-mention guidance:\n%s", prompt)
		}
		if !strings.Contains(prompt, wantSnippet) {
			t.Fatalf("Leader prompt missing truncated worker report:\n%s", prompt)
		}
		if !strings.Contains(prompt, "> @超管 这是引用") || !strings.Contains(prompt, "@超管 请更新共享记忆中的旧结论。") {
			t.Fatalf("Leader prompt should retain raw report and trailing real mention:\n%s", prompt)
		}
		if strings.Contains(prompt, output) {
			t.Fatalf("Leader prompt should not contain the full worker report")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker @Leader did not wake the Leader")
	}
}

func TestSpaceWorkerMentionGuards(t *testing.T) {
	for _, tc := range []struct {
		name             string
		stopReason       string
		errMsg           string
		isLead           bool
		batchID          string
		hop              int
		runCancelGen     int
		runtimeCancelGen int
		wantHopWarning   bool
	}{
		{name: "cancelled", stopReason: "cancelled"},
		{name: "stale cancel generation", runCancelGen: 0, runtimeCancelGen: 1},
		{name: "error", errMsg: "agent failed"},
		{name: "leader", isLead: true},
		{name: "batch worker", batchID: "batch-1"},
		{name: "hop limit", hop: maxSpaceHops, wantHopWarning: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp, err := api.CreateSpace(SpaceInput{
				Name:          "成员提及守卫",
				LeaderMode:    "agent",
				LeaderName:    "超管",
				LeaderAgentID: "claude-code",
				MemberBotIDs:  []string{"bot-fe"},
			})
			if err != nil {
				t.Fatal(err)
			}
			prompts := captureSpacePrompts(t, h)
			sessionID := sp.ActiveSessionID
			runKey := spaceRunKey(sp.ID, sessionID)
			botID, botName := "bot-fe", "前端"
			if tc.isLead {
				botID, botName = spaceLeaderBotID, "超管"
			}
			run := &spaceRun{
				runID:     "run-worker",
				spaceID:   sp.ID,
				sessionID: sessionID,
				botID:     botID,
				botName:   botName,
				isLead:    tc.isLead,
				source:    "mention",
				hop:       tc.hop,
				batchID:   tc.batchID,
				cancelGen: tc.runCancelGen,
				startedAt: now(),
			}
			run.textBuf.WriteString("@超管 请处理")
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(runKey)
			rt.cancelGen = tc.runtimeCancelGen
			rt.sessions[botID] = &spaceMemberSession{
				botID: botID, status: "running", pending: map[string]bool{}, activeRun: run,
			}
			if !tc.isLead {
				rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
					botID: spaceLeaderBotID, status: "ready", acpSessionID: "acp-leader", pending: map[string]bool{},
				}
			}
			h.spaceMu.Unlock()

			stopReason := tc.stopReason
			if stopReason == "" {
				stopReason = "end_turn"
			}
			h.finishSpaceRun(sp.ID, sessionID, botID, Event{"type": "turn_end", "stopReason": stopReason, "error": tc.errMsg})
			h.spaceRunWG.Wait()
			select {
			case params := <-prompts:
				t.Fatalf("guard unexpectedly invoked a bot: %+v", params)
			default:
			}

			if tc.wantHopWarning {
				found := false
				for _, ev := range h.spaces.transcript(runKey) {
					if ev["type"] == "notice" && ev["level"] == "warn" && strings.Contains(ev["text"].(string), "上限") {
						found = true
						break
					}
				}
				if !found {
					t.Fatal("hop limit should emit a warning without invoking the Leader")
				}
			}
		})
	}
}

func TestInvokeSpaceBotRejectsStaleCancelGeneration(t *testing.T) {
	for _, queued := range []bool{false, true} {
		name := "direct"
		if queued {
			name = "queued"
		}
		t.Run(name, func(t *testing.T) {
			h, api := newTestSpaceHost(t)
			sp, err := api.CreateSpace(SpaceInput{
				Name:          "取消竞态",
				LeaderMode:    "agent",
				LeaderName:    "超管",
				LeaderAgentID: "claude-code",
				MemberBotIDs:  []string{"bot-fe"},
			})
			if err != nil {
				t.Fatal(err)
			}
			prompts := captureSpacePrompts(t, h)
			sessionID := sp.ActiveSessionID
			runKey := spaceRunKey(sp.ID, sessionID)
			h.spaceMu.Lock()
			rt := h.spaceRuntimeLocked(runKey)
			if !queued {
				rt.cancelGen = 1
			}
			if queued {
				blockingRun := &spaceRun{runID: "run-blocking", botID: spaceLeaderBotID, cancelGen: 0}
				rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
					botID: spaceLeaderBotID, status: "running", pending: map[string]bool{}, activeRun: blockingRun,
				}
			} else {
				rt.sessions[spaceLeaderBotID] = &spaceMemberSession{
					botID: spaceLeaderBotID, status: "ready", acpSessionID: "acp-leader", pending: map[string]bool{},
				}
			}
			h.spaceMu.Unlock()

			h.invokeSpaceBot(context.Background(), sp.ID, sessionID, spaceLeaderBotID, "run-stale", "member_mention", "@超管 请处理", nil, 1, "", "", 0, 0)
			if queued {
				h.spaceMu.Lock()
				rt.cancelGen = 1
				sess := rt.sessions[spaceLeaderBotID]
				sess.activeRun = nil
				sess.status = "ready"
				h.spaceMu.Unlock()
				h.pumpSpaceQueue(sp.ID, sessionID, spaceLeaderBotID)
				h.spaceRunWG.Wait()
			}
			select {
			case params := <-prompts:
				t.Fatalf("stale cancel generation invoked a bot: %+v", params)
			default:
			}
			h.spaceMu.Lock()
			sess := rt.sessions[spaceLeaderBotID]
			staleClaimed := sess != nil && sess.activeRun != nil && sess.activeRun.runID == "run-stale"
			queueLen := 0
			if sess != nil {
				queueLen = len(sess.queue)
			}
			h.spaceMu.Unlock()
			if staleClaimed || queueLen != 0 {
				t.Fatalf("stale request was retained: claimed=%v queue=%d", staleClaimed, queueLen)
			}
		})
	}
}

func TestNewSpaceSessionReusesEmptyAndPopulatesPreview(t *testing.T) {
	_, api := newTestSpaceHost(t)

	sp, err := api.CreateSpace(SpaceInput{
		Name:         "复用测试空间",
		LeaderMode:   "bot",
		LeadBotID:    "bot-lead",
		MemberBotIDs: []string{"bot-lead", "bot-fe"},
	})
	if err != nil {
		t.Fatal(err)
	}
	initialID := sp.ActiveSessionID

	// Clicking "新建会话" while the initial session is still empty should reuse it
	reused, err := api.NewSpaceSession(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if reused.ID != initialID {
		t.Fatalf("expected empty session %s to be reused, got %s", initialID, reused.ID)
	}

	// Sending a message immediately stamps the session preview and auto-renames it
	if err := api.SendSpace(context.Background(), sp.ID, initialID, []Block{{"type": "text", "text": "优化终端高度问题"}}); err != nil {
		t.Fatal(err)
	}
	detail, err := api.OpenSpace(sp.ID, initialID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Session.Preview != "优化终端高度问题" || detail.Session.Name != "优化终端高度问题" {
		t.Fatalf("expected preview and name to be populated immediately, got name=%q preview=%q", detail.Session.Name, detail.Session.Preview)
	}

	// Now that the first session has content, NewSpaceSession creates a fresh one
	fresh, err := api.NewSpaceSession(sp.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == initialID {
		t.Fatalf("expected fresh session after previous session received messages")
	}
}
