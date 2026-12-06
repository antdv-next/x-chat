// x-chat: a desktop workbench for the coding agents on your machine.
//
//	x-chat                 the desktop app (mygo window + webview)
//	x-chat serve [flags]   no window: serve the same UI over HTTP
//	x-chat relay [flags]   zero-knowledge blind WebSocket relay for remote control
package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"github.com/antdv-next/x-chat/internal/host"
	"github.com/antdv-next/x-chat/internal/sidecar"
	"github.com/antdv-next/x-chat/internal/webdist"
)

// PushEvent carries every update of the host to the pages.
var PushEvent = mygo.NewEvent[host.Push]("push")

//go:embed package.json
var packageJSON []byte

func appVersion() string {
	var metadata struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(packageJSON, &metadata); err != nil {
		log.Fatalf("读取应用版本失败: %v", err)
	}
	return metadata.Version
}

func dataDirs() (data, cache string) {
	if d := os.Getenv("X_CHAT_DATA"); d != "" {
		return d, filepath.Join(d, "cache")
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		cfg = os.TempDir()
	}
	c, err := os.UserCacheDir()
	if err != nil {
		c = os.TempDir()
	}
	return filepath.Join(cfg, "x-chat"), filepath.Join(c, "x-chat")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "relay" {
		relay(os.Args[2:])
		return
	}
	// `mygo generate` runs the app to write the bindings; it needs no sidecar.
	if len(sidecar.Script()) == 0 && os.Getenv("MYGO_GENERATE") == "" {
		log.Fatal("sidecar 未构建：先运行 `pnpm build:sidecar`（`pnpm dev` 与 `pnpm build` 会先构建它）")
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		serve(os.Args[2:])
		return
	}
	desktop()
}

func desktop() {
	if !mygo.App.RequestSingleInstanceLock() {
		return // another x-chat has the window (and the data directory)
	}
	// Signed updates from the GitHub releases of mygo.config.ts: the plugin
	// checks in the background, once a day, and shows its window when there
	// is a newer version. Development builds and apps a package manager
	// installed cannot update themselves; the window says why.
	mygo.Use(updater.Plugin)
	data, cache := dataDirs()
	var win *mygo.Window
	var editorMu sync.Mutex
	var editorWin *mygo.Window
	var editorAlwaysOnTop bool
	var h *host.Host

	openEditorWindow := func() error {
		editorMu.Lock()
		existing := editorWin
		pinTop := editorAlwaysOnTop
		if existing != nil && !existing.IsDestroyed() {
			editorMu.Unlock()
			if existing.IsMinimized() {
				existing.Restore()
			}
			existing.Show()
			existing.Focus()
			return nil
		}
		opts := mygo.WindowOptions{
			Title:             "代码编辑器 · x-chat",
			URL:               "/?window=editor",
			Width:             920,
			Height:            680,
			MinWidth:          480,
			MinHeight:         340,
			TitleBarStyle:     mygo.TitleBarHiddenInset,
			HideWindowButtons: runtime.GOOS != "darwin",
			AlwaysOnTop:       pinTop,
			StateKey:          "workspace-editor",
		}
		if runtime.GOOS == "darwin" {
			opts.TrafficLightPosition = &mygo.Point{X: 14, Y: 14}
		}
		ew := mygo.NewWindow(opts)
		editorWin = ew
		editorMu.Unlock()

		ew.OnClosed(func() {
			editorMu.Lock()
			if editorWin == ew {
				editorWin = nil
			}
			editorMu.Unlock()
			if h != nil {
				h.MarkEditorClosed()
			}
		})
		ew.Show()
		ew.Focus()
		return nil
	}

	closeEditorWindow := func() error {
		editorMu.Lock()
		ew := editorWin
		editorMu.Unlock()
		if ew != nil && !ew.IsDestroyed() {
			ew.Close()
		}
		return nil
	}

	focusMainWindow := func() error {
		if win != nil && !win.IsDestroyed() {
			if win.IsMinimized() {
				win.Restore()
			}
			win.Show()
			win.Focus()
		}
		return nil
	}

	setEditorAlwaysOnTop := func(v bool) error {
		editorMu.Lock()
		editorAlwaysOnTop = v
		ew := editorWin
		editorMu.Unlock()
		if ew != nil && !ew.IsDestroyed() {
			ew.SetAlwaysOnTop(v)
		}
		return nil
	}

	setEditorDirty := func(v bool) error {
		editorMu.Lock()
		ew := editorWin
		editorMu.Unlock()
		if ew != nil && !ew.IsDestroyed() {
			ew.SetDocumentEdited(v)
		}
		return nil
	}

	var err error
	h, err = host.New(host.Options{
		DataDir:              data,
		CacheDir:             cache,
		Version:              appVersion(),
		Mode:                 "desktop",
		Push:                 func(p host.Push) { PushEvent.Broadcast(p) },
		OpenEditorWindow:     openEditorWindow,
		CloseEditorWindow:    closeEditorWindow,
		FocusMainWindow:      focusMainWindow,
		SetEditorAlwaysOnTop: setEditorAlwaysOnTop,
		SetEditorDirty:       setEditorDirty,
		PickFolder: func(ctx context.Context) (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:    mygo.CallerWindow(ctx),
				Title:     "选择工作目录",
				Directory: true,
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		CheckUpdates: func() { updater.CheckForUpdates() },
		Reveal:       func(path string) error { mygo.Shell.ShowItemInFolder(path); return nil },
		OpenExternal: func(target string) error {
			return mygo.Shell.OpenExternal(target)
		},
		Notify: func(conversationID, title, subtitle, body string, sound bool) error {
			if !mygo.NotificationsSupported() {
				return nil
			}
			n := mygo.NewNotification(mygo.NotificationOptions{
				Group:    conversationID,
				Title:    title,
				Subtitle: subtitle,
				Body:     body,
				Silent:   !sound,
			})
			n.OnClick(func() {
				mygo.App.Focus()
				if win != nil {
					win.Show()
					win.Focus()
				}
				if conversationID != "" {
					PushEvent.Broadcast(host.Push{Kind: "focus", ConversationID: conversationID})
				}
				n.Close()
			})
			return n.Show()
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.OnDidBecomeActive(func() { mygo.ClearNotifications() })
	mygo.BindAs("Host", host.NewAPI(h))
	// Also in development builds: a plain `go build` has no embedded frontend
	// of its own, and this is what serves the page then.
	mygo.SetFrontend(webdist.FS())

	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:         "x-chat",
			URL:           "/",
			Width:         1200,
			Height:        800,
			MinWidth:      860,
			MinHeight:     540,
			TitleBarStyle: mygo.TitleBarHiddenInset,
			// The page draws the window controls, except on macOS where the
			// traffic lights are the ones users expect (the page keeps clear of
			// them with --titlebar padding).
			HideWindowButtons: runtime.GOOS != "darwin",
		}
		if runtime.GOOS == "darwin" {
			opts.TrafficLightPosition = &mygo.Point{X: 18, Y: 18}
		}
		win = mygo.NewWindow(opts)
		win.OnClosed(func() {
			_ = closeEditorWindow()
		})
		if runtime.GOOS == "darwin" {
			mygo.App.SetMenu(appMenu())
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { h.Close() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	h.Close()
}

func appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "x-chat", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

func serve(args []string) {
	fl := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fl.String("addr", "127.0.0.1:4311", "listen address")
	token := fl.String("token", os.Getenv("X_CHAT_TOKEN"), "access token (default: random; empty with -no-auth)")
	noAuth := fl.Bool("no-auth", false, "serve without an access token (only on trusted networks)")
	dist := fl.String("dist", "", "serve the frontend from this directory instead of the embedded one")
	_ = fl.Parse(args)

	data, cache := dataDirs()
	release, ok, err := host.Lock(data)
	if err != nil {
		log.Fatalf("数据目录不可用：%v", err)
	}
	if !ok {
		fmt.Printf("x-chat 已经在运行（pid %d），窗口在那边。\n", host.Holder(data))
		return
	}
	defer release()
	hub := host.NewHub()
	h, err := host.New(host.Options{DataDir: data, CacheDir: cache, Version: appVersion(), Mode: "web", Push: hub.Push})
	if err != nil {
		log.Fatal(err)
	}
	if *noAuth {
		*token = ""
	} else if *token == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		*token = hex.EncodeToString(b)
	}
	var frontend fs.FS = webdist.FS()
	if *dist != "" {
		frontend = os.DirFS(*dist)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	printServeBanner(appVersion(), ln.Addr().String(), *token, data)

	srv := &http.Server{Handler: host.Handler(host.NewAPI(h), hub, frontend, *token)}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		h.Close()
		_ = srv.Close()
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func stdoutSupportsColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func printServeBanner(version, listenAddr, token, dataDir string) {
	color := stdoutSupportsColor()
	style := func(code, s string) string {
		if !color {
			return s
		}
		return "\x1b[" + code + "m" + s + "\x1b[0m"
	}
	green := func(s string) string { return style("32", s) }
	cyan := func(s string) string { return style("36", s) }
	bold := func(s string) string { return style("1", s) }
	boldGreen := func(s string) string { return style("1;32", s) }
	dim := func(s string) string { return style("2", s) }
	yellow := func(s string) string { return style("33", s) }

	query := ""
	if token != "" {
		query = "?token=" + token
	}
	hostPart, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		hostPart = listenAddr
		port = ""
	}
	formatURL := func(h string) string {
		if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
			h = "[" + h + "]"
		}
		if port != "" {
			return fmt.Sprintf("http://%s:%s/%s", h, port, query)
		}
		return fmt.Sprintf("http://%s/%s", h, query)
	}

	badge := boldGreen("X-CHAT") + " " + green("v"+version)
	status := dim("ready")
	if token == "" {
		status += " " + yellow("(no-auth)")
	}
	fmt.Printf("\n  %s  %s\n\n", badge, status)

	arrow := green("➜")
	isWildcard := hostPart == "" || hostPart == "0.0.0.0" || hostPart == "::"
	isLoopback := hostPart == "127.0.0.1" || hostPart == "::1" || hostPart == "localhost"

	if isWildcard {
		fmt.Printf("  %s  %s   %s\n", arrow, bold("Local:"), cyan(formatURL("localhost")))
		lanIPs := host.DiscoverLANIPs()
		if len(lanIPs) == 0 {
			fmt.Printf("  %s  %s %s\n", arrow, bold("Network:"), dim("未检测到局域网 IP"))
		} else {
			for _, ip := range lanIPs {
				fmt.Printf("  %s  %s %s\n", arrow, bold("Network:"), cyan(formatURL(ip)))
			}
		}
	} else if isLoopback {
		fmt.Printf("  %s  %s   %s\n", arrow, bold("Local:"), cyan(formatURL(hostPart)))
		hintPort := port
		if hintPort == "" {
			hintPort = "4311"
		}
		fmt.Printf("  %s  %s %s\n", arrow, bold("Network:"), dim(fmt.Sprintf("use -addr 0.0.0.0:%s to expose", hintPort)))
	} else {
		fmt.Printf("  %s  %s  %s\n", arrow, bold("Server:"), cyan(formatURL(hostPart)))
	}
	fmt.Printf("  %s  %s    %s\n\n", dim("➜"), dim("Data:"), dim(dataDir))
}

func relay(args []string) {
	fl := flag.NewFlagSet("relay", flag.ExitOnError)
	addr := fl.String("addr", "0.0.0.0:4312", "listen address")
	token := fl.String("token", os.Getenv("X_CHAT_RELAY_TOKEN"), "optional shared access token")
	_ = fl.Parse(args)

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	rs := host.NewRelayServer(*token)
	srv := &http.Server{Handler: rs.Handler()}
	fmt.Printf("x-chat %s blind relay listening on ws://%s\n", appVersion(), ln.Addr().String())
	if *token != "" {
		fmt.Println("  auth: token required")
	} else {
		fmt.Println("  auth: open (all payloads stay E2EE between host and client)")
	}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		_ = srv.Close()
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
