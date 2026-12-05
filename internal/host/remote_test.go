package host

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestRemoteCryptoCipherAndReplay(t *testing.T) {
	hostPub, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostEph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientEph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cNonce, _ := randomBytes(16)
	sNonce, _ := randomBytes(16)

	transcript, err := remoteTranscript(clientPub, clientEph.PublicKey().Bytes(), cNonce, hostPub, hostEph.PublicKey().Bytes(), sNonce)
	if err != nil {
		t.Fatal(err)
	}
	sSig := remoteSignTranscript(hostPriv, "server", transcript)
	cSig := remoteSignTranscript(clientPriv, "client", transcript)
	if !remoteVerifyTranscript(hostPub, "server", transcript, sSig) {
		t.Fatal("server signature failed verification")
	}
	if remoteVerifyTranscript(hostPub, "client", transcript, sSig) {
		t.Fatal("role separation failed")
	}
	if !remoteVerifyTranscript(clientPub, "client", transcript, cSig) {
		t.Fatal("client signature failed verification")
	}

	hostKeys, err := deriveRemoteSessionKeys(hostEph, clientEph.PublicKey().Bytes(), transcript)
	if err != nil {
		t.Fatal(err)
	}
	clientKeys, err := deriveRemoteSessionKeys(clientEph, hostEph.PublicKey().Bytes(), transcript)
	if err != nil {
		t.Fatal(err)
	}
	hc, err := newHostE2EECipher(hostKeys)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := newClientE2EECipher(clientKeys)
	if err != nil {
		t.Fatal(err)
	}

	f1 := cc.Seal([]byte(`{"kind":"ping","id":"1"}`))
	f2 := cc.Seal([]byte(`{"kind":"ping","id":"2"}`))

	// Out-of-order frame must fail.
	if _, err := hc.Open(f2); err == nil {
		t.Fatal("expected out-of-order frame to be rejected")
	}
	// Correct order succeeds.
	p1, err := hc.Open(f1)
	if err != nil || string(p1) != `{"kind":"ping","id":"1"}` {
		t.Fatalf("open f1 failed: %q err=%v", p1, err)
	}
	// Replay of f1 must fail.
	if _, err := hc.Open(f1); err == nil {
		t.Fatal("expected replayed frame to be rejected")
	}
	// Tampered ciphertext must fail.
	tampered := append([]byte(nil), f2...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := hc.Open(tampered); err == nil {
		t.Fatal("expected tampered frame to be rejected")
	}
	// Authentic f2 succeeds after failed attempts (recvSeq unchanged on error).
	p2, err := hc.Open(f2)
	if err != nil || string(p2) != `{"kind":"ping","id":"2"}` {
		t.Fatalf("open f2 failed: %q err=%v", p2, err)
	}

	// Host -> client direction works as well.
	sf := hc.Seal([]byte("hello client"))
	sp, err := cc.Open(sf)
	if err != nil || string(sp) != "hello client" {
		t.Fatalf("host->client failed: %q err=%v", sp, err)
	}
}

// testRemoteDialClient performs the client side of x-chat-remote/v1 E2EE handshake.
type testRemoteClient struct {
	pub    ed25519.PublicKey
	priv   ed25519.PrivateKey
	pubB64 string
}

func newTestRemoteClient(t *testing.T) *testRemoteClient {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &testRemoteClient{pub: pub, priv: priv, pubB64: b64uEncode(pub)}
}

func (tc *testRemoteClient) connect(
	t *testing.T,
	wsURL string,
	expectedHostPub string,
	pairCode string,
	onPending func(),
) (*websocket.Conn, *e2eeCipher, error) {
	t.Helper()
	ws, err := dialWSWithToken(wsURL, "")
	if err != nil {
		return nil, nil, err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	cNonce, _ := randomBytes(16)
	if err := sendWSJSON(ws, remoteClientHello{
		Type:            "client_hello",
		Protocol:        remoteProtocolVersion,
		ClientPubKey:    tc.pubB64,
		ClientEphemeral: b64uEncode(eph.PublicKey().Bytes()),
		ClientNonce:     b64uEncode(cNonce),
		ClientName:      "Test Phone",
		PairCode:        pairCode,
	}); err != nil {
		ws.Close()
		return nil, nil, err
	}

	var sh remoteServerHello
	for {
		var raw string
		if err := websocket.Message.Receive(ws, &raw); err != nil {
			ws.Close()
			return nil, nil, err
		}
		var env map[string]any
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			ws.Close()
			return nil, nil, err
		}
		switch env["type"] {
		case "pair_pending":
			if onPending != nil {
				onPending()
			}
			continue
		case "error":
			ws.Close()
			msg, _ := env["message"].(string)
			code, _ := env["code"].(string)
			return nil, nil, &testRemoteErr{code: code, msg: msg}
		case "server_hello":
			if err := json.Unmarshal([]byte(raw), &sh); err != nil {
				ws.Close()
				return nil, nil, err
			}
		}
		break
	}

	if expectedHostPub != "" && sh.HostPubKey != expectedHostPub {
		ws.Close()
		t.Fatalf("host pubkey mismatch: got %s want %s", sh.HostPubKey, expectedHostPub)
	}
	hostPubRaw, err := b64uDecode(sh.HostPubKey)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	serverEphRaw, err := b64uDecode(sh.ServerEphemeral)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	serverNonce, err := b64uDecode(sh.ServerNonce)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	serverSig, err := b64uDecode(sh.ServerSig)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	transcript, err := remoteTranscript(tc.pub, eph.PublicKey().Bytes(), cNonce, hostPubRaw, serverEphRaw, serverNonce)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	if !remoteVerifyTranscript(ed25519.PublicKey(hostPubRaw), "server", transcript, serverSig) {
		ws.Close()
		t.Fatal("invalid server signature")
	}
	clientSig := remoteSignTranscript(tc.priv, "client", transcript)
	if err := sendWSJSON(ws, remoteClientAuth{
		Type:      "client_auth",
		ClientSig: b64uEncode(clientSig),
	}); err != nil {
		ws.Close()
		return nil, nil, err
	}
	keys, err := deriveRemoteSessionKeys(eph, serverEphRaw, transcript)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	cipher, err := newClientE2EECipher(keys)
	if err != nil {
		ws.Close()
		return nil, nil, err
	}
	return ws, cipher, nil
}

type testRemoteErr struct {
	code string
	msg  string
}

func (e *testRemoteErr) Error() string { return e.code + ": " + e.msg }

func newTestHostWithRemote(t *testing.T) (*Host, *API, string) {
	t.Helper()
	dir := t.TempDir()
	h, err := New(Options{
		DataDir:  dir,
		CacheDir: filepath.Join(dir, "cache"),
		Version:  "0.0.6-test",
		Mode:     "desktop",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	api := NewAPI(h)
	s := h.getSettings()
	s.Remote.Enabled = true
	s.Remote.ListenAddr = "127.0.0.1:0"
	s.Remote.DeviceName = "Test-Mac"
	if _, err := api.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	st := api.RemoteStatus()
	if !st.Running || st.ListenAddr == "" {
		t.Fatalf("expected remote listener running, got %+v", st)
	}
	wsURL := "ws://" + st.ListenAddr + "/api/remote/ws"
	return h, api, wsURL
}

func TestRemotePairingRPCBlobPushAndRevoke(t *testing.T) {
	h, api, wsURL := newTestHostWithRemote(t)
	st := api.RemoteStatus()
	client := newTestRemoteClient(t)

	// 1. Unauthorized without pair code must fail.
	if _, _, err := client.connect(t, wsURL, st.HostPubKey, "", nil); err == nil {
		t.Fatal("expected unauthorized client without pairCode to fail")
	}

	// 2. Start pairing, connect, approve on desktop, establish E2EE session.
	pair, err := api.RemoteStartPair()
	if err != nil || pair.Code == "" {
		t.Fatalf("RemoteStartPair failed: %+v err=%v", pair, err)
	}

	ws, cipher, err := client.connect(t, wsURL, st.HostPubKey, pair.Code, func() {
		go func() {
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				cur := api.RemoteStatus()
				if len(cur.PendingPairs) > 0 {
					_ = api.RemoteApprovePair(cur.PendingPairs[0].ID)
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
		}()
	})
	if err != nil {
		t.Fatalf("paired connect failed: %v", err)
	}
	defer ws.Close()

	// Helper to send encrypted wire message and read until matching kind/id.
	sendMsg := func(m remoteWireMsg) {
		b, _ := json.Marshal(m)
		if err := websocket.Message.Send(ws, cipher.Seal(b)); err != nil {
			t.Fatalf("send encrypted frame: %v", err)
		}
	}
	recvMsg := func() remoteWireMsg {
		_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		var frame []byte
		if err := websocket.Message.Receive(ws, &frame); err != nil {
			t.Fatalf("recv encrypted frame: %v", err)
		}
		plain, err := cipher.Open(frame)
		if err != nil {
			t.Fatalf("open encrypted frame: %v", err)
		}
		var m remoteWireMsg
		if err := json.Unmarshal(plain, &m); err != nil {
			t.Fatalf("unmarshal wire msg: %v", err)
		}
		return m
	}

	// 3. RPC call: Bootstrap succeeds over E2EE.
	sendMsg(remoteWireMsg{Kind: "rpc_req", ID: "r1", Method: "Bootstrap", Args: []json.RawMessage{}})
	res := recvMsg()
	if res.Kind != "rpc_res" || res.ID != "r1" || res.Error != "" {
		t.Fatalf("unexpected Bootstrap rpc_res: %+v", res)
	}
	bootMap, ok := res.Result.(map[string]any)
	if !ok || bootMap["version"] != "0.0.6-test" {
		t.Fatalf("unexpected Bootstrap payload: %+v", res.Result)
	}

	// 4. Desktop-only & pairing-approval methods must be blocked remotely.
	for _, blocked := range []string{"PickFolder", "RemoteApprovePair", "RemoteRevokeClient"} {
		sendMsg(remoteWireMsg{Kind: "rpc_req", ID: "blk-" + blocked, Method: blocked, Args: []json.RawMessage{}})
		r := recvMsg()
		if r.Error == "" {
			t.Fatalf("expected %s to be blocked over remote", blocked)
		}
	}

	// 5. Encrypted workspace blob streaming.
	workDir := t.TempDir()
	sample := []byte("hello encrypted workspace file!\n" + strings.Repeat("A", 1024))
	if err := os.WriteFile(filepath.Join(workDir, "demo.txt"), sample, 0o644); err != nil {
		t.Fatal(err)
	}
	sendMsg(remoteWireMsg{Kind: "blob_req", ID: "b1", Cwd: workDir, Path: "demo.txt"})
	var gotBlob []byte
	for {
		m := recvMsg()
		if m.Kind == "blob_err" {
			t.Fatalf("blob_err: %s", m.Error)
		}
		if m.Kind != "blob_chunk" || m.ID != "b1" {
			continue
		}
		if m.Data != "" {
			chunk, err := base64.StdEncoding.DecodeString(m.Data)
			if err != nil {
				t.Fatal(err)
			}
			gotBlob = append(gotBlob, chunk...)
		}
		if m.EOF {
			break
		}
	}
	if string(gotBlob) != string(sample) {
		t.Fatalf("blob mismatch: got %d bytes, want %d bytes", len(gotBlob), len(sample))
	}

	// 6. Host Push fan-out reaches remote client encrypted.
	h.opts.Push(Push{Kind: "focus", ConversationID: "conv-remote-42"})
	pmsg := recvMsg()
	if pmsg.Kind != "push" || pmsg.Push == nil || pmsg.Push.ConversationID != "conv-remote-42" {
		t.Fatalf("unexpected push frame: %+v", pmsg)
	}

	// 7. Revoking client immediately closes live session and blocks reconnect.
	if err := api.RemoteRevokeClient(client.pubB64); err != nil {
		t.Fatalf("RemoteRevokeClient failed: %v", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	var dummy []byte
	if err := websocket.Message.Receive(ws, &dummy); err == nil {
		t.Fatal("expected live session to close after revoke")
	}
	if _, _, err := client.connect(t, wsURL, st.HostPubKey, "", nil); err == nil {
		t.Fatal("expected revoked client reconnect to fail")
	}
}

func TestRemoteBlindRelayEndToEnd(t *testing.T) {
	const relayToken = "relay-secret-123"
	relay := NewRelayServer(relayToken)
	relaySrv := httptest.NewServer(relay.Handler())
	defer relaySrv.Close()

	relayWSBase := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	h, api, _ := newTestHostWithRemote(t)
	s := h.getSettings()
	s.Remote.RelayURL = relayWSBase
	s.Remote.RelayToken = relayToken
	if _, err := api.SaveSettings(s); err != nil {
		t.Fatal(err)
	}

	// Wait for host to register with blind relay.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if api.RemoteStatus().RelayStatus == "connected" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	st := api.RemoteStatus()
	if st.RelayStatus != "connected" {
		t.Fatalf("host did not connect to relay: %+v", st)
	}

	// Pre-authorize a client via normal pair flow through the relay itself!
	pair, err := api.RemoteStartPair()
	if err != nil {
		t.Fatal(err)
	}
	client := newTestRemoteClient(t)
	clientRelayURL := relayWSBase + "/relay/client/" + st.DeviceID + "?token=" + relayToken

	// Wrong relay token must be rejected.
	badURL := relayWSBase + "/relay/client/" + st.DeviceID + "?token=wrong"
	if _, _, err := client.connect(t, badURL, st.HostPubKey, pair.Code, nil); err == nil {
		t.Fatal("expected bad relay token to fail")
	}

	ws, cipher, err := client.connect(t, clientRelayURL, st.HostPubKey, pair.Code, func() {
		go func() {
			dl := time.Now().Add(2 * time.Second)
			for time.Now().Before(dl) {
				cur := api.RemoteStatus()
				if len(cur.PendingPairs) > 0 {
					_ = api.RemoteApprovePair(cur.PendingPairs[0].ID)
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
		}()
	})
	if err != nil {
		t.Fatalf("E2EE connect via blind relay failed: %v", err)
	}
	defer ws.Close()

	// Call Bootstrap over E2EE through the blind relay.
	reqBytes, _ := json.Marshal(remoteWireMsg{Kind: "rpc_req", ID: "relay-1", Method: "Bootstrap", Args: []json.RawMessage{}})
	if err := websocket.Message.Send(ws, cipher.Seal(reqBytes)); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	var frame []byte
	if err := websocket.Message.Receive(ws, &frame); err != nil {
		t.Fatal(err)
	}
	plain, err := cipher.Open(frame)
	if err != nil {
		t.Fatal(err)
	}
	var res remoteWireMsg
	if err := json.Unmarshal(plain, &res); err != nil || res.ID != "relay-1" || res.Error != "" {
		t.Fatalf("unexpected relay rpc_res: %+v err=%v", res, err)
	}
}

func TestRemoteWebhooks(t *testing.T) {
	var mu sync.Mutex
	var received []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Redacted by default: should not contain secret command details.
	title, body := buildWebhookCopy("need_you", "MacBook", "Fix auth", "rm -rf /secret", false)
	if strings.Contains(body, "rm -rf") || strings.Contains(title, "rm -rf") {
		t.Fatalf("redacted webhook leaked details: title=%q body=%q", title, body)
	}
	_, bodyFull := buildWebhookCopy("need_you", "MacBook", "Fix auth", "Run tests", true)
	if !strings.Contains(bodyFull, "Run tests") {
		t.Fatalf("detailed webhook missing detail: %q", bodyFull)
	}

	for _, preset := range []string{"bark", "feishu", "dingtalk", "wecom", "telegram", "custom"} {
		wh := RemoteWebhook{
			ID:     preset,
			Name:   preset,
			Preset: preset,
			URL:    srv.URL,
			Secret: "chat-42",
		}
		if err := sendRemoteWebhook(context.Background(), wh, "Test Title", "Test Body", "https://remote.example"); err != nil {
			t.Fatalf("preset %s failed: %v", preset, err)
		}
	}
	mu.Lock()
	n := len(received)
	mu.Unlock()
	if n != 6 {
		t.Fatalf("expected 6 webhook deliveries, got %d", n)
	}
}
