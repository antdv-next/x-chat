package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSpaceMigrationFixture(t *testing.T, events []Event) (*spaceStore, SpaceSession, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	store, err := openSpaceStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	sess := SpaceSession{ID: "ss-synthetic", Name: "synthetic", CreatedAt: 1, UpdatedAt: 2}
	store.spaces["space-synthetic"] = &Space{ID: "space-synthetic", ActiveSessionID: sess.ID}
	store.sessions["space-synthetic"] = []*SpaceSession{&sess}
	root := store.sessionDir("space-synthetic", sess.ID)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	legacy = append(legacy, '\n')
	if err := os.WriteFile(filepath.Join(root, "transcript.json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	return store, sess, root, legacy
}

func readSpaceMigrationTestJSON(t *testing.T, filename string, target any) {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func TestSpaceMigrationPreservesLegacyAndMigrates(t *testing.T) {
	largeOutput := strings.Repeat("tool-output-", spaceV2ToolDetailLimit/12+10)
	events := []Event{
		{"type": "user_message", "id": "user-1", "seq": 4, "t": 10, "text": "hello"},
		{"type": "bot_run_start", "runId": "run-1", "seq": 8, "t": 11, "botId": "bot-1", "botName": "Worker"},
		{"type": "message_delta", "runId": "run-1", "seq": 9, "t": 12, "text": "hello"},
		{"type": "message_delta", "runId": "run-1", "seq": 10, "t": 13, "text": " world"},
		{"type": "tool_call", "runId": "run-1", "seq": 11, "t": 14, "toolCall": map[string]any{"toolCallId": "tool-1", "rawOutput": largeOutput}},
		{"type": "tool_call_update", "runId": "run-1", "seq": 12, "t": 15, "toolCall": map[string]any{"toolCallId": "tool-1", "status": "completed"}},
		{"type": "plan", "runId": "run-1", "seq": 13, "t": 16, "entries": []any{"one"}},
		{"type": "plan", "runId": "run-1", "seq": 14, "t": 17, "entries": []any{"one", "two"}},
		{"type": "permission_request", "runId": "run-1", "seq": 15, "t": 18, "requestId": "permission-1", "toolCall": map[string]any{"toolCallId": "tool-1", "title": "approve"}},
		{"type": "permission_resolved", "runId": "run-1", "seq": 16, "t": 19, "requestId": "permission-1", "optionId": "allow", "auto": true},
		{"type": "bot_run_end", "runId": "run-1", "seq": 20, "t": 20, "stopReason": "completed"},
		{"type": "notice", "id": "notice-1", "seq": 21, "t": 21, "text": "done"},
		{"type": "user_message", "id": "user-2", "seq": 25, "t": 22, "text": "thanks"},
	}
	store, sess, root, legacy := newSpaceMigrationFixture(t, events)

	artifactData := []byte("synthetic image bytes")
	artifactID := sha256Hex(artifactData)
	artifactDir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, artifactID), artifactData, 0o600); err != nil {
		t.Fatal(err)
	}
	// Include an already-externalized image block as well as inline large tool
	// output, exercising both legacy artifact copying and normalization.
	events[2]["blocks"] = []any{map[string]any{"type": "image", "artifactRef": map[string]any{
		"artifactId": artifactID, "path": "artifacts/" + artifactID, "size": len(artifactData), "sha256": artifactID,
	}}}
	legacy, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	legacy = append(legacy, '\n')
	if err := os.WriteFile(filepath.Join(root, "transcript.json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotLegacy, legacy) {
		t.Fatal("legacy transcript bytes changed")
	}
	gotArtifact, err := os.ReadFile(filepath.Join(artifactDir, artifactID))
	if err != nil || !bytes.Equal(gotArtifact, artifactData) {
		t.Fatalf("legacy artifact not preserved: %v", err)
	}

	var manifest SpaceSessionManifest
	readSpaceMigrationTestJSON(t, filepath.Join(root, "session.json"), &manifest)
	if manifest.StorageState != SpaceStorageV2 || manifest.LatestSeq != 25 || manifest.FirstPage == "" || manifest.IndexHead == "" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	if len(manifest.OpenRuns) != 0 || len(manifest.PendingPermissions) != 0 {
		t.Fatalf("sealed run/permission leaked into manifest: %+v", manifest)
	}

	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	_, page, items, hasMore, _ := repo.openSummary()
	if page == nil || len(items) != 4 || hasMore {
		t.Fatalf("unexpected index summary: page=%+v items=%d hasMore=%v", page, len(items), hasMore)
	}
	if items[0].ItemID != "user-1" || items[1].ItemID != "run-1" || items[2].ItemID != "notice-1" || items[3].ItemID != "user-2" {
		t.Fatalf("unexpected canonical item grouping: %+v", items)
	}
	if !items[1].HasArtifacts || items[1].Status != "completed" || !items[1].Shard.Sealed {
		t.Fatalf("unexpected run summary: %+v", items[1])
	}
	shard, err := repo.shard("run-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(shard.Events) != 6 {
		t.Fatalf("got %d canonical run events, want 6: %+v", len(shard.Events), shard.Events)
	}
	byType := map[string]Event{}
	for _, event := range shard.Events {
		byType[spaceEventType(event)] = event
	}
	if byType["message_delta"]["text"] != "hello world" || byType["message_delta"]["eventId"] != "event-9" {
		t.Fatalf("delta folding/identity mismatch: %+v", byType["message_delta"])
	}
	if byType["tool_call"]["eventId"] != "event-11" || byType["tool_call"]["toolCall"].(map[string]any)["status"] != "completed" {
		t.Fatalf("tool folding/identity mismatch: %+v", byType["tool_call"])
	}
	if byType["plan"]["eventId"] != "event-13" || len(byType["plan"]["entries"].([]any)) != 2 {
		t.Fatalf("plan folding/identity mismatch: %+v", byType["plan"])
	}
	call := byType["tool_call"]["toolCall"].(map[string]any)
	detailRef := spaceString(call, "detailRef")
	if detailRef == "" {
		t.Fatal("large tool output was not externalized")
	}
	detail, err := repo.toolDetail("tool-1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Data["rawOutput"] != largeOutput {
		t.Fatal("externalized tool output did not round trip")
	}

	var metadata spaceMigrationMetadata
	readSpaceMigrationTestJSON(t, filepath.Join(root, "migration.json"), &metadata)
	if metadata.State != spaceMigrationCommitted || metadata.Legacy.SHA256 != sha256Hex(legacy) || metadata.Legacy.Size != int64(len(legacy)) {
		t.Fatalf("unexpected migration metadata: %+v", metadata)
	}
	journal, err := os.ReadFile(filepath.Join(root, "migration", "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{spaceMigrationStarted, spaceMigrationStaged, spaceMigrationCommitted} {
		if !bytes.Contains(journal, []byte(`"state":"`+state+`"`)) {
			t.Fatalf("journal missing %s: %s", state, journal)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "migration", "staging")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging not cleaned: %v", err)
	}
	// A second call is an idempotent no-op and still preserves legacy bytes.
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
}

func TestSpaceMigrationFailureRollbackAndRetry(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "user-1", "seq": 1, "text": "synthetic"},
	})
	originalWrite := spaceMigrationAtomicWrite
	t.Cleanup(func() { spaceMigrationAtomicWrite = originalWrite })
	failCommit := true
	spaceMigrationAtomicWrite = func(filename string, data []byte) error {
		if failCommit && filepath.Base(filename) == "session.json" && bytes.Contains(data, []byte(`"storageState": "v2"`)) {
			return errors.New("synthetic commit failure")
		}
		return originalWrite(filename, data)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err == nil || !strings.Contains(err.Error(), "synthetic commit failure") {
		t.Fatalf("expected injected commit failure, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "session.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("authoritative manifest exists after rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "migration", "staging")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging exists after rollback: %v", err)
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(gotLegacy, legacy) {
		t.Fatalf("legacy changed after rollback: %v", err)
	}
	var metadata spaceMigrationMetadata
	readSpaceMigrationTestJSON(t, filepath.Join(root, "migration.json"), &metadata)
	if metadata.State != spaceMigrationRolledBack || metadata.Error == "" || metadata.Attempt != 1 {
		t.Fatalf("unexpected rollback metadata: %+v", metadata)
	}
	journal, err := os.ReadFile(filepath.Join(root, "migration", "journal.jsonl"))
	if err != nil || !bytes.Contains(journal, []byte(`"state":"rolled_back"`)) {
		t.Fatalf("rollback not journaled: %v %s", err, journal)
	}

	failCommit = false
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	readSpaceMigrationTestJSON(t, filepath.Join(root, "migration.json"), &metadata)
	if metadata.State != spaceMigrationCommitted || metadata.Attempt != 2 {
		t.Fatalf("unexpected retry metadata: %+v", metadata)
	}
	var manifest SpaceSessionManifest
	readSpaceMigrationTestJSON(t, filepath.Join(root, "session.json"), &manifest)
	if manifest.StorageState != SpaceStorageV2 {
		t.Fatalf("retry did not commit: %+v", manifest)
	}
}

func TestSpaceMigrationRecoversCrashStagedJournal(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "bot_run_start", "runId": "run-open", "seq": 1, "botId": "bot-1"},
		{"type": "message_delta", "runId": "run-open", "seq": 2, "text": "still running"},
	})
	journalPath := filepath.Join(root, "migration", "journal.jsonl")
	staging := filepath.Join(root, "migration", "staging")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "partial"), []byte("incomplete"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendSpaceMigrationJournal(journalPath, spaceMigrationJournalRecord{Seq: 1, State: spaceMigrationStarted, Attempt: 1, Timestamp: 1}); err != nil {
		t.Fatal(err)
	}
	if err := appendSpaceMigrationJournal(journalPath, spaceMigrationJournalRecord{Seq: 2, State: spaceMigrationStaged, Attempt: 1, Timestamp: 2}); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(staging, "partial")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("crash staging was not discarded: %v", err)
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(gotLegacy, legacy) {
		t.Fatalf("legacy changed during crash recovery: %v", err)
	}
	var manifest SpaceSessionManifest
	readSpaceMigrationTestJSON(t, filepath.Join(root, "session.json"), &manifest)
	if manifest.StorageState != SpaceStorageV2 || len(manifest.OpenRuns) != 1 || manifest.OpenRuns[0].RunID != "run-open" {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	shard, err := repo.shard("run-open")
	if err != nil {
		t.Fatal(err)
	}
	if shard.Item.Shard.Sealed {
		t.Fatal("open run was sealed during migration")
	}
	if _, err := repo.append(Event{"type": "message_delta", "runId": "run-open", "text": "after migration"}); err != nil {
		t.Fatalf("migrated open run is not appendable: %v", err)
	}
}

func TestSpaceMigrationRetriesCrashLeftMigratingManifest(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "user-1", "seq": 7, "text": "preserved"},
	})
	metadata := spaceMigrationMetadata{Version: 1, SpaceID: "space-synthetic", SessionID: sess.ID, State: spaceMigrationStarted, Attempt: 1, UpdatedAt: 1}
	if err := writeSpaceMigrationMetadata(filepath.Join(root, "migration.json"), metadata); err != nil {
		t.Fatal(err)
	}
	if err := writeSpaceMigrationManifest(filepath.Join(root, "session.json"), SpaceSessionManifest{
		SchemaVersion: spaceV2SchemaVersion, SpaceID: "space-synthetic", SessionID: sess.ID, StorageState: SpaceStorageMigrating,
	}); err != nil {
		t.Fatal(err)
	}
	runKey := spaceRunKey("space-synthetic", sess.ID)
	repo, err := store.repositoryForRunKey(runKey, false)
	if err != nil || repo != nil {
		t.Fatalf("unfinished migration must use legacy reader: repo=%v err=%v", repo, err)
	}
	if events := store.transcript(runKey); len(events) != 1 || events[0]["text"] != "preserved" {
		t.Fatalf("legacy fallback lost events: %+v", events)
	}
	repo, err = store.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	if repo.storageState() != SpaceStorageV2 || repo.latestSequence() != 7 {
		t.Fatalf("migration did not resume: state=%v seq=%d", repo.storageState(), repo.latestSequence())
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(gotLegacy, legacy) {
		t.Fatalf("legacy changed during recovery: %v", err)
	}
}

func TestSpaceMigrationRejectsUnflushedLegacyWithoutWriting(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "user-1", "seq": 1, "text": "on disk"},
	})
	store.events[spaceRunKey("space-synthetic", sess.ID)] = []Event{
		{"type": "user_message", "id": "user-1", "seq": 1, "text": "newer in memory"},
	}
	store.dirty["ev:"+spaceRunKey("space-synthetic", sess.ID)] = true
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err == nil || !strings.Contains(err.Error(), "unflushed") {
		t.Fatalf("expected unflushed snapshot rejection, got %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatalf("legacy changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "migration", "journal.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration began before snapshot validation: %v", err)
	}
}

func TestSpaceMigrationLargeSyntheticTranscriptBoundedAndStable(t *testing.T) {
	events := []Event{}
	for i := 0; i < 450; i++ {
		events = append(events, Event{"type": "user_message", "id": fmt.Sprintf("user-%03d", i), "seq": i + 1, "text": "synthetic prompt"})
	}
	events = append(events, Event{"type": "bot_run_start", "runId": "run-large", "seq": len(events) + 1, "botId": "bot-large"})
	delta := strings.Repeat("x", 1024)
	for i := 0; i < 2500; i++ {
		events = append(events, Event{"type": "message_delta", "runId": "run-large", "seq": len(events) + 1, "text": delta})
	}
	events = append(events, Event{"type": "tool_call", "runId": "run-large", "seq": len(events) + 1, "toolCall": map[string]any{"toolCallId": "tool-large", "rawInput": strings.Repeat("i", 128)}})
	events = append(events, Event{"type": "tool_call_update", "runId": "run-large", "seq": len(events) + 1, "toolCall": map[string]any{"toolCallId": "tool-large", "status": "completed"}})
	events = append(events, Event{"type": "bot_run_end", "runId": "run-large", "seq": len(events) + 1, "stopReason": "completed"})
	store, sess, root, legacy := newSpaceMigrationFixture(t, events)
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	manifest, page, items, hasMore, _ := repo.openSummary()
	if manifest.StorageState != SpaceStorageV2 || page == nil || len(page.Items) > spaceV2IndexMaxItems || !hasMore {
		t.Fatalf("unbounded latest page: items=%d hasMore=%v", len(page.Items), hasMore)
	}
	summary, err := json.Marshal(struct {
		Manifest *SpaceSessionManifest `json:"manifest"`
		Page     *SpaceIndexPage       `json:"page"`
	}{manifest, page})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) >= spaceV2IndexMaxBytes {
		t.Fatalf("OpenSpace summary too large: %d", len(summary))
	}
	shard, err := repo.shard("run-large")
	if err != nil {
		t.Fatal(err)
	}
	if len(shard.Events) != 4 {
		t.Fatalf("got %d folded run events, want 4", len(shard.Events))
	}
	if shard.Events[1]["eventId"] != "event-452" {
		t.Fatalf("unstable first delta id: %v", shard.Events[1]["eventId"])
	}
	if shard.Events[2]["eventId"] != "event-2952" {
		t.Fatalf("unstable tool id: %v", shard.Events[2]["eventId"])
	}
	partCount := 0
	for _, part := range shard.Item.Shard.Parts {
		partCount++
		if part.Size > spaceV2ShardMaxBytes {
			t.Fatalf("oversized shard part: %d", part.Size)
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(part.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if sha256Hex(data) != part.SHA256 {
			t.Fatal("shard part hash mismatch")
		}
	}
	if partCount < 2 {
		t.Fatalf("large transcript did not split into bounded parts: %d", partCount)
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(gotLegacy, legacy) {
		t.Fatalf("large legacy transcript changed: %v", err)
	}
	if len(items) != 51 {
		t.Fatalf("unexpected latest index page size: %d", len(items))
	}
}

func TestSpaceMigrationNewSessionIsNoOp(t *testing.T) {
	store, sess, root, _ := newSpaceMigrationFixture(t, []Event{})
	if err := os.Remove(filepath.Join(root, "transcript.json")); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "session.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration created a manifest for a new session: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "migration", "journal.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration journaled a new session: %v", err)
	}
}

func TestSpaceMigrationReplaysJournalEvents(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "user-legacy", "seq": 1, "text": "legacy"},
	})
	journalEvent := Event{"type": "user_message", "id": "user-journal", "seq": 2, "text": "journal"}
	if err := appendSpaceMigrationJournal(filepath.Join(root, "migration", "journal.jsonl"), spaceMigrationJournalRecord{
		Seq: 2, State: "event", Event: journalEvent, Timestamp: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatal(err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	events, err := repo.fullTranscript()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0]["id"] != "user-legacy" || events[1]["id"] != "user-journal" || eventSeq(events[1]) != 2 {
		t.Fatalf("journal replay mismatch: %+v", events)
	}
	gotLegacy, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(gotLegacy, legacy) {
		t.Fatalf("legacy changed during journal replay: %v", err)
	}
}

func TestSpaceMigrationRejectsCorruptLegacyArtifact(t *testing.T) {
	store, sess, root, legacy := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "user-1", "seq": 1, "text": "synthetic"},
	})
	artifactID := strings.Repeat("a", 64)
	if err := os.MkdirAll(filepath.Join(root, "artifacts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "artifacts", artifactID), []byte("not the named content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("expected artifact validation failure, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "session.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest exists after artifact rollback: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "transcript.json"))
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatalf("legacy changed after artifact rollback: %v", err)
	}
}

func TestSpaceMigrationEmptyLegacyTranscript(t *testing.T) {
	store, sess, root, _ := newSpaceMigrationFixture(t, []Event{})
	if err := os.WriteFile(filepath.Join(root, "transcript.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("empty legacy transcript should migrate: %v", err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	events, err := repo.fullTranscript()
	if err != nil || len(events) != 0 {
		t.Fatalf("unexpected transcript after empty migration: %d %v", len(events), err)
	}
	if _, err := repo.append(Event{"type": "user_message", "id": "u-after", "text": "after empty migration"}); err != nil {
		t.Fatal(err)
	}
}

func TestSpaceMigrationRotatedOpenRunKeepsAllParts(t *testing.T) {
	events := []Event{{"type": "bot_run_start", "runId": "long-open", "seq": 1, "botId": "bot-1"}}
	chunk := strings.Repeat("x", 1024)
	for i := range 3000 {
		events = append(events, Event{"type": "message_delta", "runId": "long-open", "seq": int64(i + 2), "text": chunk})
	}
	store, sess, root, _ := newSpaceMigrationFixture(t, events)
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("rotated open run did not migrate: %v", err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	shard, err := repo.shard("long-open")
	if err != nil {
		t.Fatal(err)
	}
	if shard.Item.Shard.Sealed {
		t.Fatal("open run was sealed during migration")
	}
	if len(shard.Item.Shard.Parts) == 0 {
		t.Fatalf("rotated open run dropped sealed parts: %+v", shard.Item.Shard)
	}
	if _, err := repo.append(Event{"type": "message_delta", "runId": "long-open", "text": "after migration"}); err != nil {
		t.Fatalf("migrated open run is not appendable: %v", err)
	}
	if _, err := repo.append(Event{"type": "bot_run_end", "runId": "long-open", "stopReason": "end_turn"}); err != nil {
		t.Fatal(err)
	}
	_ = root
}

func TestSpaceMigrationFailureBacksOffRetries(t *testing.T) {
	store, sess, root, _ := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "u-1", "seq": 1, "text": "kept"},
	})
	originalWrite := spaceMigrationAtomicWrite
	t.Cleanup(func() { spaceMigrationAtomicWrite = originalWrite })
	spaceMigrationAtomicWrite = func(filename string, data []byte) error {
		if filepath.Base(filename) == "session.json" && bytes.Contains(data, []byte(`"storageState": "v2"`)) {
			return errors.New("synthetic commit failure")
		}
		return originalWrite(filename, data)
	}
	runKey := spaceRunKey("space-synthetic", sess.ID)
	repo, err := store.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	if repo.storageState() != SpaceStorageLegacy {
		t.Fatalf("failed migration produced a %q repository", repo.storageState())
	}
	var metadata spaceMigrationMetadata
	readSpaceMigrationTestJSON(t, filepath.Join(root, "migration.json"), &metadata)
	if metadata.Attempt != 1 {
		t.Fatalf("unexpected initial attempt count: %d", metadata.Attempt)
	}
	repo, err = store.repositoryForRunKey(runKey, true)
	if err != nil {
		t.Fatal(err)
	}
	if repo.storageState() != SpaceStorageLegacy {
		t.Fatalf("retry published a %q repository", repo.storageState())
	}
	readSpaceMigrationTestJSON(t, filepath.Join(root, "migration.json"), &metadata)
	if metadata.Attempt != 1 {
		t.Fatalf("failed migration was retried immediately: attempt=%d", metadata.Attempt)
	}
}

func TestSpaceMigrationRunlessDeltasKeepPerItemIdentity(t *testing.T) {
	store, sess, _, _ := newSpaceMigrationFixture(t, []Event{
		{"type": "message_delta", "seq": 1, "text": "a"},
		{"type": "message_delta", "seq": 2, "text": "b"},
	})
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("runId-less deltas did not migrate: %v", err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	events, err := repo.fullTranscript()
	if err != nil || len(events) != 2 {
		t.Fatalf("runId-less delta transcript: %d %v", len(events), err)
	}
	if eventSeq(events[0]) != 1 || eventSeq(events[1]) != 2 {
		t.Fatalf("runId-less delta order changed: %+v", events)
	}
}

func TestSpaceMigrationEmptyRunIDStartStaysOpen(t *testing.T) {
	store, sess, _, _ := newSpaceMigrationFixture(t, []Event{
		{"type": "bot_run_start", "runId": "", "seq": 1},
		{"type": "bot_run_end", "runId": "", "seq": 2, "stopReason": "end_turn"},
	})
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("empty runId start did not migrate: %v", err)
	}
	var manifest SpaceSessionManifest
	readSpaceMigrationTestJSON(t, filepath.Join(store.sessionDir("space-synthetic", sess.ID), "session.json"), &manifest)
	if len(manifest.OpenRuns) != 1 || manifest.OpenRuns[0].RunID != "system-1" {
		t.Fatalf("unexpected open runs after empty runId migration: %+v", manifest.OpenRuns)
	}
}

func TestSpaceMigrationCompactedNonMonotonicSeq(t *testing.T) {
	// Real v1 transcripts compacted tool_call_update into earlier tool_call events
	// and overwrote tool_call.seq with the update's seq, leaving interleaved
	// permission_request events with smaller seq values.
	store, sess, _, _ := newSpaceMigrationFixture(t, []Event{
		{"type": "user_message", "id": "u-1", "seq": 1, "t": 1000, "blocks": []any{map[string]any{"type": "text", "text": "check"}}},
		{"type": "bot_run_start", "runId": "run-1", "botId": "__leader__", "botName": "PM", "seq": 2, "t": 1001},
		{"type": "thought_delta", "runId": "run-1", "seq": 17, "text": "thinking"},
		{"type": "tool_call", "runId": "run-1", "seq": 25, "toolCall": map[string]any{"toolCallId": "tc-1", "title": "run cmd", "status": "completed"}},
		{"type": "permission_request", "runId": "run-1", "requestId": "perm-1", "seq": 21, "toolCall": map[string]any{"toolCallId": "tc-1", "title": "run cmd"}},
		{"type": "tool_call", "runId": "run-1", "seq": 29, "toolCall": map[string]any{"toolCallId": "tc-2", "title": "edit", "status": "completed"}},
		{"type": "permission_request", "runId": "run-1", "requestId": "perm-2", "seq": 26, "toolCall": map[string]any{"toolCallId": "tc-2", "title": "edit"}},
		{"type": "message_delta", "runId": "run-1", "seq": 30, "text": "done"},
		{"type": "bot_run_end", "runId": "run-1", "seq": 31, "stopReason": "end_turn", "t": 1020},
	})
	if err := migrateLegacySpaceSession(store, "space-synthetic", sess.ID, sess); err != nil {
		t.Fatalf("compacted non-monotonic seq transcript did not migrate: %v", err)
	}
	repo, err := newSpaceSessionRepository(store, "space-synthetic", sess.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	events, err := repo.fullTranscript()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 9 {
		t.Fatalf("expected 9 migrated events, got %d", len(events))
	}
	var prev int64
	for i, ev := range events {
		seq := eventSeq(ev)
		if seq <= prev {
			t.Fatalf("event %d seq %d not strictly increasing after %d", i, seq, prev)
		}
		prev = seq
	}
}
