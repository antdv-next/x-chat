package host

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestStoreRetriesFailedTranscriptWrite(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		store.mu.Lock()
		defer store.mu.Unlock()
		if store.timer != nil {
			store.timer.Stop()
			store.timer = nil
		}
	})

	const id = "retry"
	path := store.path(id)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	store.create(Meta{ID: id})
	store.append(id, Event{"type": "message_delta", "text": "before"})
	store.flush()

	store.mu.Lock()
	transcriptPending, indexPending := store.dirty[id], store.dirty[indexKey]
	retryScheduled := store.timer != nil
	store.mu.Unlock()
	if !transcriptPending || indexPending || !retryScheduled {
		t.Fatalf("after failed write: transcript pending=%v, index pending=%v, retry scheduled=%v", transcriptPending, indexPending, retryScheduled)
	}

	store.append(id, Event{"type": "message_delta", "text": " and after"})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(flushRetryDelay + 3*time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var events []Event
		if err := json.Unmarshal(data, &events); err != nil {
			t.Fatal(err)
		}
		if len(events) != 1 || events[0]["text"] != "before and after" {
			t.Fatalf("retry wrote stale events: %v", events)
		}
		return
	}
	t.Fatal("retry did not write the transcript")
}

func TestOpenStoreHealsLegacyTruncatedAutoTitle(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	const fullText = "收录超时错误提示调整：之前是：当前服务繁忙，响应超出预期，请稍后重试"
	st.create(Meta{
		ID:      "c-auto",
		Title:   oneLine(fullText, 28),
		Preview: oneLine(fullText, 80),
	})
	st.append("c-auto", Event{
		"type": "user_message",
		"blocks": []map[string]any{
			{"type": "text", "text": fullText},
		},
	})
	st.create(Meta{
		ID:          "c-locked",
		Title:       "用户手动加的省略号…",
		TitleLocked: true,
	})
	st.flush()

	reopened, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		reopened.mu.Lock()
		defer reopened.mu.Unlock()
		if reopened.timer != nil {
			reopened.timer.Stop()
			reopened.timer = nil
		}
	})

	autoMeta, ok := reopened.meta("c-auto")
	if !ok || autoMeta.Title != fullText {
		t.Fatalf("expected healed full title %q, got %q", fullText, autoMeta.Title)
	}
	lockedMeta, ok := reopened.meta("c-locked")
	if !ok || lockedMeta.Title != "用户手动加的省略号…" {
		t.Fatalf("expected locked title untouched, got %q", lockedMeta.Title)
	}
}

func TestStoreTranscriptLRUEviction(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.flush)
	st.maxEv = 2

	for _, id := range []string{"c1", "c2", "c3"} {
		st.create(Meta{ID: id, Title: id})
		st.append(id,
			Event{"type": "user_message", "text": "msg-" + id},
			Event{"type": "turn_end", "stopReason": "end_turn"},
		)
	}
	// Dirty transcripts are never evicted before flush.
	st.mu.Lock()
	if len(st.events) != 3 {
		st.mu.Unlock()
		t.Fatalf("expected dirty transcripts to remain resident, got %d", len(st.events))
	}
	st.mu.Unlock()

	st.flush()
	st.mu.Lock()
	if len(st.events) != 2 {
		st.mu.Unlock()
		t.Fatalf("expected LRU eviction down to 2 after flush, got %d", len(st.events))
	}
	if _, stillLoaded := st.events["c1"]; stillLoaded {
		st.mu.Unlock()
		t.Fatal("expected oldest conversation c1 to be evicted")
	}
	st.mu.Unlock()

	// Evicted conversation transparently reloads from disk on read.
	evs := st.transcript("c1")
	if len(evs) != 2 || evs[0]["text"] != "msg-c1" {
		t.Fatalf("expected c1 to reload from disk, got %+v", evs)
	}
}

func TestStoreKeepsStreamingTranscriptResident(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.flush)
	st.maxEv = 1
	st.create(Meta{ID: "c1", Title: "c1"})
	st.create(Meta{ID: "c2", Title: "c2"})
	st.append("c1", Event{"type": "user_message", "text": "one"})
	st.append("c2", Event{"type": "user_message", "text": "two"})
	st.flush()

	st.mu.Lock()
	if len(st.events) != 2 {
		st.mu.Unlock()
		t.Fatalf("streaming transcripts were evicted after flush: %d", len(st.events))
	}
	st.mu.Unlock()

	st.append("c1", Event{"type": "turn_end", "stopReason": "end_turn"})
	st.flush()
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, ok := st.events["c1"]; ok {
		t.Fatal("turned-over transcript stayed pinned in memory")
	}
	if _, ok := st.events["c2"]; !ok {
		t.Fatal("still-streaming transcript was evicted")
	}
}
