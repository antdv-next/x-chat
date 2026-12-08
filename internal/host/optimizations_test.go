package host

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }
func (w failingWriter) Close() error              { return nil }

func TestSidecarCallCleansPendingOnEncodeAndWriteError(t *testing.T) {
	p := &sidecarProc{
		stdin:   failingWriter{err: errors.New("broken pipe")},
		pending: map[int64]chan rpcResponse{},
		dead:    make(chan struct{}),
	}

	// Unmarshalable params must fail and delete the pending entry.
	if err := p.call(context.Background(), "bad", make(chan int), nil); err == nil {
		t.Fatal("expected marshal error")
	}
	p.mu.Lock()
	n := len(p.pending)
	p.mu.Unlock()
	if n != 0 {
		t.Fatalf("pending map leaked %d entry after marshal error", n)
	}

	// Write failure must also delete the pending entry.
	if err := p.call(context.Background(), "ping", map[string]any{"ok": true}, nil); err == nil {
		t.Fatal("expected write error")
	}
	p.mu.Lock()
	n = len(p.pending)
	p.mu.Unlock()
	if n != 0 {
		t.Fatalf("pending map leaked %d entry after write error", n)
	}
}

func TestPruneOldSidecarScripts(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "sidecar-current.mjs")
	recent := filepath.Join(dir, "sidecar-recent.mjs")
	stale := filepath.Join(dir, "sidecar-stale.mjs")
	other := filepath.Join(dir, "notes.txt")

	for _, f := range []string{keep, recent, stale, other} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-10 * 24 * time.Hour)
	for _, f := range []string{keep, stale, other} {
		if err := os.Chtimes(f, oldTime, oldTime); err != nil {
			t.Fatal(err)
		}
	}

	pruneOldSidecarScripts(dir, "sidecar-current.mjs", 7*24*time.Hour)

	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale sidecar script to be removed, stat err = %v", err)
	}
	for _, f := range []string{keep, recent, other} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("expected %s to remain, stat err = %v", filepath.Base(f), err)
		}
	}
}

func TestSaveSettingsRestrictsFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not enforced on Windows")
	}
	dir := t.TempDir()
	s := loadSettings(dir)
	s.Remote.RelayToken = "secret-token"
	if err := saveSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("settings.json perm = %#o, want 0600", perm)
	}
}

func TestHubPushFastPathAndDelivery(t *testing.T) {
	hub := NewHub()
	// Zero subscribers: Push should be a no-op without panicking.
	hub.Push(Push{Kind: "notice"})

	ch := hub.subscribe()
	hub.Push(Push{Kind: "notice"})
	select {
	case b := <-ch:
		if !strings.Contains(string(b), `"kind":"notice"`) {
			t.Fatalf("unexpected push payload: %s", string(b))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for hub push")
	}

	hub.unsubscribe(ch)
	if got := hub.subCount.Load(); got != 0 {
		t.Fatalf("subCount = %d after unsubscribe, want 0", got)
	}
}

func TestRemotePairThrottlesFailuresWithoutInvalidatingCode(t *testing.T) {
	dataDir := t.TempDir()
	h, err := New(Options{DataDir: dataDir, CacheDir: t.TempDir(), Version: "test", Mode: "desktop"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)

	rm := h.Remote()
	rm.mu.Lock()
	rm.enabled = true
	rm.mu.Unlock()

	pairSess, err := rm.StartPair()
	if err != nil {
		t.Fatal(err)
	}
	if pairSess.Code == "" {
		t.Fatal("expected non-empty pair code")
	}

	mux := http.NewServeMux()
	rm.MountRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/remote/ws"

	// dial performs one pairing handshake and hands the first notice to after.
	dial := func(pub ed25519.PublicKey, code string, after func(ws *websocket.Conn, notice string)) {
		eph, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		nonce := make([]byte, 16)
		_, _ = rand.Read(nonce)
		ws, err := websocket.Dial(wsURL, "", "http://localhost")
		if err != nil {
			t.Fatalf("dial ws: %v", err)
		}
		defer ws.Close()
		hello := remoteClientHello{
			Type:            "client_hello",
			Protocol:        remoteProtocolVersion,
			ClientPubKey:    b64uEncode(pub),
			ClientEphemeral: b64uEncode(eph.PublicKey().Bytes()),
			ClientNonce:     b64uEncode(nonce),
			ClientName:      "test-client",
			PairCode:        code,
		}
		if err := sendWSJSON(ws, hello); err != nil {
			t.Fatalf("send hello: %v", err)
		}
		var raw string
		if err := websocket.Message.Receive(ws, &raw); err != nil {
			t.Fatalf("recv notice: %v", err)
		}
		after(ws, raw)
	}

	flooder, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < remotePairMaxFailures; i++ {
		dial(flooder, "000-000", func(_ *websocket.Conn, raw string) {
			if !strings.Contains(raw, `"unauthorized"`) {
				t.Fatalf("attempt %d: expected unauthorized, got %s", i+1, raw)
			}
		})
	}

	// A wrong-code flood must never cancel the operator's active code.
	rm.mu.Lock()
	stillActive := rm.activePair != nil
	rm.mu.Unlock()
	if !stillActive {
		t.Fatal("active pair code was invalidated by failed attempts")
	}

	// The flooder is throttled, even with the correct code.
	dial(flooder, pairSess.Code, func(_ *websocket.Conn, raw string) {
		if !strings.Contains(raw, `"unauthorized"`) {
			t.Fatalf("expected throttled client to be refused, got %s", raw)
		}
	})

	// A fresh client with the correct code still reaches the approval step.
	fresh, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dial(fresh, pairSess.Code, func(ws *websocket.Conn, raw string) {
		if !strings.Contains(raw, `"pair_pending"`) {
			t.Fatalf("expected pair_pending for a fresh client, got %s", raw)
		}
		rm.mu.Lock()
		for _, entry := range rm.pendingPairs {
			entry.ch <- true
		}
		rm.mu.Unlock()
		// Wait for server_hello so the handler is not left waiting on client_auth.
		var hello string
		if err := websocket.Message.Receive(ws, &hello); err != nil {
			t.Fatalf("recv server_hello: %v", err)
		}
	})

	// Once the code is consumed, a late reconnect with the old code is not a
	// guess at a usable code, so it must not count towards the throttle.
	stale, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dial(stale, pairSess.Code, func(_ *websocket.Conn, raw string) {
		if !strings.Contains(raw, `"unauthorized"`) {
			t.Fatalf("expected unauthorized after the code was consumed, got %s", raw)
		}
	})
	rm.mu.Lock()
	_, tracked := rm.pairFailures[remoteFingerprint(stale)]
	rm.mu.Unlock()
	if tracked {
		t.Fatal("connect after code consumption was counted as a failed pairing attempt")
	}
}
