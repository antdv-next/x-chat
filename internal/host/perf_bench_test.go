package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func BenchmarkStoreStreamingAppend(b *testing.B) {
	events := make([]Event, 0, 2100)
	events = append(events, Event{"type": "user_message", "id": "u1", "blocks": []Block{{"type": "text", "text": "hello"}}})
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("call-%d", i)
		events = append(events, Event{
			"type":     "tool_call",
			"toolCall": map[string]any{"toolCallId": id, "title": "read file", "status": "pending"},
		})
		for u := 0; u < 3; u++ {
			events = append(events, Event{
				"type":     "tool_call_update",
				"toolCall": map[string]any{"toolCallId": id, "status": "completed", "output": "ok"},
			})
		}
	}
	for i := 0; i < 2000; i++ {
		events = append(events, Event{"type": "message_delta", "text": "streaming token chunk "})
	}
	events = append(events, Event{"type": "turn_end", "stopReason": "end_turn"})

	s, err := openStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(s.flush)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		s.mu.Lock()
		s.metas["c1"] = &Meta{ID: "c1", Title: "bench"}
		s.events["c1"] = []Event{}
		delete(s.streams, "c1")
		s.mu.Unlock()
		b.StartTimer()

		for _, ev := range events {
			s.append("c1", ev)
		}
		_ = s.transcript("c1")
	}
}

func BenchmarkSpaceStoreStreamingAppend(b *testing.B) {
	events := make([]Event, 0, 2100)
	events = append(events, Event{"type": "bot_run_start", "runId": "r1", "botId": "b1", "botName": "Bot1"})
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("sc-%d", i)
		events = append(events, Event{
			"type":     "tool_call",
			"runId":    "r1",
			"toolCall": map[string]any{"toolCallId": id, "title": "edit", "status": "pending"},
		})
		for u := 0; u < 3; u++ {
			events = append(events, Event{
				"type":     "tool_call_update",
				"runId":    "r1",
				"toolCall": map[string]any{"toolCallId": id, "status": "completed"},
			})
		}
	}
	for i := 0; i < 2000; i++ {
		events = append(events, Event{"type": "message_delta", "runId": "r1", "text": "space streaming chunk "})
	}

	s, err := openSpaceStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(s.flush)
	sp := s.create(Space{ID: "sp1", Name: "Bench"})
	runKey := spaceRunKey(sp.ID, sp.ActiveSessionID)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		s.mu.Lock()
		s.events[runKey] = []Event{}
		delete(s.streams, runKey)
		s.seqs[runKey] = 0
		s.mu.Unlock()
		b.StartTimer()

		for _, ev := range events {
			s.append(runKey, ev)
		}
		_ = s.transcript(runKey)
	}
}

func setupSearchFixture(b *testing.B) string {
	b.Helper()
	root := b.TempDir()
	line := "const payload = computeWorkspaceIndex(items, options); // normal source code line\n"
	bigBody := strings.Repeat(line, 120) // ~10 KB per file
	matchBody := strings.Repeat(line, 60) + "func NeedleTargetFunction(x int) int { return x + 1 }\n" + strings.Repeat(line, 60)

	// 200 searchable source files (~2 MB total) + 120 files inside excluded dir.
	for i := 0; i < 200; i++ {
		dir := filepath.Join(root, fmt.Sprintf("pkg%02d", i%10))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		content := bigBody
		if i == 137 || i == 191 {
			content = matchBody
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file_%03d.ts", i)), []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	excl := filepath.Join(root, "generated")
	if err := os.MkdirAll(excl, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 120; i++ {
		if err := os.WriteFile(filepath.Join(excl, fmt.Sprintf("gen_%03d.ts", i)), []byte(bigBody), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	return root
}

func BenchmarkWorkspaceSearchLiteralCI(b *testing.B) {
	root := setupSearchFixture(b)
	opts := WorkspaceSearchOptions{Exclude: "generated"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := searchWorkspaceContent(context.Background(), root, "needletargetfunction", opts)
		if err != nil {
			b.Fatal(err)
		}
		if res.TotalMatches != 2 {
			b.Fatalf("expected 2 matches, got %d", res.TotalMatches)
		}
	}
}

func BenchmarkWorkspaceSearchLiteralCS(b *testing.B) {
	root := setupSearchFixture(b)
	opts := WorkspaceSearchOptions{CaseSensitive: true, Exclude: "generated"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := searchWorkspaceContent(context.Background(), root, "NeedleTargetFunction", opts)
		if err != nil {
			b.Fatal(err)
		}
		if res.TotalMatches != 2 {
			b.Fatalf("expected 2 matches, got %d", res.TotalMatches)
		}
	}
}

func BenchmarkSpaceDispatchBlocksProse(b *testing.B) {
	prose := strings.Repeat("这是一段普通的 Markdown 回复，讨论架构设计与性能优化，不包含派发标签。\n", 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if blocks := spaceDispatchBlocks(prose); len(blocks) != 0 {
			b.Fatalf("expected 0 blocks, got %d", len(blocks))
		}
	}
}

func BenchmarkSpaceDispatchBlocksMixed(b *testing.B) {
	text := strings.Repeat("分析完成，下面派发任务给成员处理。\n", 100) +
		"\n<dispatch>\n```json\n[{\"to\":\"bot-a\",\"task\":\"检查构建与 <dispatch> 示例\"},{\"to\":\"bot-b\",\"task\":\"补充测试\"}]\n```\n</dispatch>\n"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if blocks := spaceDispatchBlocks(text); len(blocks) != 1 {
			b.Fatalf("expected 1 block, got %d", len(blocks))
		}
	}
}

func BenchmarkFindSpaceMentions(b *testing.B) {
	members := make([]Bot, 10)
	for i := range members {
		members[i] = Bot{ID: fmt.Sprintf("bot-%d", i), Name: fmt.Sprintf("Engineer-%d", i)}
	}
	text := strings.Repeat("Normal discussion line without mentions. ", 80) + "@Engineer-7 please check this."
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hits := findSpaceMentions(text, members)
		if len(hits) != 1 {
			b.Fatalf("expected 1 hit, got %d", len(hits))
		}
	}
}

// Head-to-head 100x+ scaling benchmarks on realistic large workloads:
// 1) Long streaming turn (8,000 deltas ≈ 176KB response): old O(N^2) compact vs new O(1)-amortized streamCompactState
// 2) Case-insensitive literal scan over a 500KB file: old regexp (?i) vs new SIMD indexFoldASCIIBytes
func BenchmarkStreaming8KDeltas_OldQuadraticVsNewLinear(b *testing.B) {
	deltas := make([]Event, 8000)
	for i := range deltas {
		deltas[i] = Event{"type": "message_delta", "text": "streaming token chunk "}
	}

	b.Run("OldQuadraticCompact", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var ev []Event
			for _, e := range deltas {
				ev = compact(ev, e)
			}
			if len(ev) != 1 {
				b.Fatalf("expected 1 merged event, got %d", len(ev))
			}
		}
	})

	b.Run("NewStreamCompactState", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var ev []Event
			st := newStreamCompactState()
			for _, e := range deltas {
				ev = st.compact(ev, e, false)
			}
			st.materialize(ev)
			if len(ev) != 1 {
				b.Fatalf("expected 1 merged event, got %d", len(ev))
			}
		}
	})
}

func BenchmarkSearchMatcher500KB_OldRegexpVsNewSIMD(b *testing.B) {
	data := []byte(strings.Repeat("const payload = computeWorkspaceIndex(items, options); // normal line\n", 7200))
	reOld := regexp.MustCompile(`(?i)` + regexp.QuoteMeta("needletargetfunction"))
	mNew, err := compileSearchMatcher("needletargetfunction", WorkspaceSearchOptions{})
	if err != nil {
		b.Fatal(err)
	}

	b.Run("OldRegexpCI", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if reOld.Match(data) {
				b.Fatal("unexpected match")
			}
		}
	})

	b.Run("NewSIMDIndexFoldCI", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if mNew.matchBytes(data) {
				b.Fatal("unexpected match")
			}
		}
	})
}
