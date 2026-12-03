package host

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestAgentUpdateVersions(t *testing.T) {
	if got := auParseVersion("2.1.303 (Claude Code)"); got != "2.1.303" {
		t.Fatalf("got %q, want 2.1.303", got)
	}
	if auCompareVersions("0.153.2", "0.162.1") != -1 {
		t.Fatalf("expected 0.153.2 < 0.162.1")
	}
	if auCompareVersions("1.0.0", "1.0.0-rc.1") != 1 {
		t.Fatalf("expected release > prerelease")
	}
}

func TestGrokAgentUpdateMetadata(t *testing.T) {
	spec, ok := auMatchAgent(auDefaultAgents(), "grok")
	if !ok {
		t.Fatal("grok 不在默认 agent 列表中")
	}
	if spec.Bin != "grok" || spec.NpmPackage != "@xai-official/grok" {
		t.Fatalf("Grok metadata = %+v", spec)
	}
	if !reflect.DeepEqual(spec.MiseTools, []string{"npm:@xai-official/grok"}) {
		t.Fatalf("MiseTools = %v", spec.MiseTools)
	}
	want := []string{"grok", "update"}
	if got := auBuildUpgradeCommand(spec, auChannelInstall{Channel: auChannelNative}, auCommandOptions{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("native update = %v, want %v", got, want)
	}
	want = []string{"npm", "install", "-g", "@xai-official/grok@latest", "--no-fund", "--no-audit", "--loglevel=http"}
	if got := auBuildUpgradeCommand(spec, auChannelInstall{Channel: auChannelNpm}, auCommandOptions{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("npm update = %v, want %v", got, want)
	}
}

func TestGrokInstallChannelClassification(t *testing.T) {
	spec, ok := auMatchAgent(auDefaultAgents(), "grok")
	if !ok {
		t.Fatal("grok 不在默认 agent 列表中")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	nativeDir := filepath.Join(home, ".grok", "bin")
	foundNativeDir := false
	for _, dir := range spec.NativeDirs {
		if dir == nativeDir {
			foundNativeDir = true
			break
		}
	}
	if !foundNativeDir {
		t.Fatalf("NativeDirs = %v, want %s", spec.NativeDirs, nativeDir)
	}

	t.Run("npm global", func(t *testing.T) {
		root := t.TempDir()
		npmRoot := filepath.Join(root, "node_modules")
		bin := filepath.Join(npmRoot, ".bin", "grok")
		got := auClassifyPath(bin, spec, auClassifyContext{
			Facts:    auSystemFacts{NpmRoots: []string{npmRoot}},
			Realpath: func(path string) (string, error) { return path, nil },
		})
		if got.Channel != auChannelNpm {
			t.Fatalf("channel = %q, want npm", got.Channel)
		}
	})

	t.Run("mise install", func(t *testing.T) {
		install := filepath.Join(t.TempDir(), "npm-xai-official-grok", "1.0.100")
		bin := filepath.Join(install, "node_modules", ".bin", "grok")
		got := auClassifyPath(bin, spec, auClassifyContext{
			Facts:    auSystemFacts{MiseInstallPaths: []string{install}},
			Realpath: func(path string) (string, error) { return path, nil },
		})
		if got.Channel != auChannelMise {
			t.Fatalf("channel = %q, want mise", got.Channel)
		}
	})

	t.Run("native install", func(t *testing.T) {
		bin := filepath.Join(nativeDir, "grok")
		got := auClassifyPath(bin, spec, auClassifyContext{
			Realpath:          func(path string) (string, error) { return path, nil },
			NativeBinaryCheck: func(string) bool { return true },
		})
		if got.Channel != auChannelNative {
			t.Fatalf("channel = %q, want native", got.Channel)
		}
	})
}

func TestAgentUpdateClassifyAndInspect(t *testing.T) {
	agent := auAgentSpec{
		ID:         "codex",
		Name:       "Codex",
		Bin:        "codex",
		MiseTools:  []string{"npm:@openai/codex"},
		NpmPackage: "@openai/codex",
	}
	active := auMiseToolMap{
		"npm:@openai/codex": {{
			Version:          "0.153.2",
			RequestedVersion: "0.153.2",
			InstallPath:      "/Users/u/.local/share/mise/installs/npm-openai-codex/0.153.2",
			Installed:        true,
			Active:           true,
		}},
	}
	res := auInspectAgent(agent, []string{"/Users/u/.local/share/mise/shims/codex"}, auInspectDeps{
		Facts: auSystemFacts{
			MiseDataDir: "/Users/u/.local/share/mise",
			MiseShimDir: "/Users/u/.local/share/mise/shims",
		},
		Active:           active,
		Installed:        active,
		ChannelAvailable: map[AgentUpdateChannel]bool{auChannelMise: true},
		MiseUpgradePlan:  func(string) (string, int) { return "0.162.1", 0 },
		Realpath:         func(string) (string, error) { return "/Users/u/.local/bin/mise", nil },
		Options:          auCommandOptions{Bump: true, MinimumReleaseAge: "0"},
	})
	if res.Status != auStatusOutdated {
		t.Fatalf("status = %q, want outdated (note=%q)", res.Status, res.Note)
	}
	wantCmd := []string{"mise", "upgrade", "npm:@openai/codex", "--bump", "--minimum-release-age", "0"}
	if !reflect.DeepEqual(res.Command, wantCmd) {
		t.Fatalf("command = %v, want %v", res.Command, wantCmd)
	}
}

func TestQoderMiseMetadataAndClassification(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 路径语义")
	}
	spec, ok := auMatchAgent(auDefaultAgents(), "qoder")
	if !ok {
		t.Fatal("qoder 不在默认 agent 列表中")
	}
	if !reflect.DeepEqual(spec.MiseTools, []string{"npm:@qoder-ai/qodercli"}) {
		t.Fatalf("MiseTools = %v", spec.MiseTools)
	}
	if spec.NpmPackage != "@qoder-ai/qodercli" {
		t.Fatalf("NpmPackage = %q", spec.NpmPackage)
	}

	// mise 管理的 Node：npm prefix -g 落在 mise installs 下，必须优先判成 mise。
	install := filepath.Join(`C:\Users\u\AppData\Local\mise\installs`, "npm-qoder-ai-qodercli", "1.1.96")
	bin := filepath.Join(install, "node_modules", ".bin", "qoder.cmd")
	got := auClassifyPath(bin, spec, auClassifyContext{
		Facts: auSystemFacts{
			MiseShimDir:      filepath.Join(`C:\Users\u\AppData\Local\mise`, "shims"),
			MiseInstallPaths: []string{install},
			NpmRoots: []string{
				filepath.Join(install, "node_modules"),
				filepath.Join(`C:\Users\u\AppData\Local\mise\installs`, "node", "24.20.0"),
			},
		},
		Realpath: func(p string) (string, error) { return p, nil },
	})
	if got.Channel != auChannelMise {
		t.Fatalf("channel = %q, want mise", got.Channel)
	}

	// 生效文件在 mise 管理的 Node 全局 bin 下（npm prefix -g），同样算 mise。
	nodeBin := filepath.Join(`C:\Users\u\AppData\Local\mise\installs`, "node", "24.20.0", "qoder.cmd")
	got = auClassifyPath(nodeBin, spec, auClassifyContext{
		Facts: auSystemFacts{
			MiseDataDir:      filepath.Join(`C:\Users\u`, "AppData", "Local", "mise"),
			MiseShimDir:      filepath.Join(`C:\Users\u\AppData\Local\mise`, "shims"),
			MiseInstallPaths: []string{install, filepath.Join(`C:\Users\u`, "AppData", "Local", "mise")},
			NpmRoots:         []string{filepath.Join(`C:\Users\u\AppData\Local\mise\installs`, "node", "24.20.0")},
		},
		Realpath: func(p string) (string, error) { return p, nil },
	})
	if got.Channel != auChannelMise {
		t.Fatalf("channel = %q, want mise (node global bin under mise)", got.Channel)
	}
}

func TestAuDefaultMiseDataDir(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅 Windows 语义")
	}
	home := `C:\Users\u`
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	want := filepath.Join(localAppData, "mise")
	if got := auDefaultMiseDataDir(home); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Windows 上 agent 最常见的两种装法：mise shim 与 npm 全局 shim。
// 两者都是普通文件，realpath 不会像 Unix 那样解析进包目录。
func TestAgentUpdateWindowsShims(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 路径语义")
	}
	home := `C:\Users\u`
	localAppData := filepath.Join(home, "AppData", "Local")
	var spec auAgentSpec
	for _, s := range auDefaultAgents() {
		if s.ID == "claude-code" {
			spec = s
			break
		}
	}

	t.Run("mise shim with registry tool name", func(t *testing.T) {
		shim := filepath.Join(localAppData, "mise", "shims", "claude.exe")
		active := auMiseToolMap{
			"claude": {{
				Version:          "2.1.303",
				RequestedVersion: "2.1.303",
				InstallPath:      filepath.Join(localAppData, "mise", "installs", "claude", "2.1.303"),
				Installed:        true,
				Active:           true,
			}},
		}
		res := auInspectAgent(spec, []string{shim}, auInspectDeps{
			Facts: auSystemFacts{
				MiseDataDir: filepath.Join(localAppData, "mise"),
				MiseShimDir: filepath.Join(localAppData, "mise", "shims"),
			},
			Active:           active,
			Installed:        active,
			ChannelAvailable: map[AgentUpdateChannel]bool{auChannelMise: true},
			MiseUpgradePlan:  func(string) (string, int) { return "2.1.400", 0 },
			Realpath:         func(p string) (string, error) { return p, nil },
			Options:          auCommandOptions{Bump: true, MinimumReleaseAge: "0"},
		})
		if res.Status != auStatusOutdated {
			t.Fatalf("status = %q, want outdated (note=%q)", res.Status, res.Note)
		}
		wantCmd := []string{"mise", "upgrade", "claude", "--bump", "--minimum-release-age", "0"}
		if !reflect.DeepEqual(res.Command, wantCmd) {
			t.Fatalf("command = %v, want %v", res.Command, wantCmd)
		}
	})

	t.Run("npm global shim", func(t *testing.T) {
		npmDir := filepath.Join(home, "AppData", "Roaming", "npm")
		shim := filepath.Join(npmDir, "claude.cmd")
		inst := auClassifyPath(shim, spec, auClassifyContext{
			Facts: auSystemFacts{
				NpmRoots: []string{
					filepath.Join(npmDir, "node_modules"),
					npmDir, // npm prefix -g
				},
			},
			Realpath: func(p string) (string, error) { return p, nil },
		})
		if inst.Channel != auChannelNpm {
			t.Fatalf("channel = %q, want npm", inst.Channel)
		}
	})
}

func TestAuRunCmdStreamReportsLines(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	var lines []string
	var mu sync.Mutex
	res := auRunCmdStream(context.Background(), os.Environ(), "", 10*time.Second,
		[]string{"sh", "-c", "echo one; echo two >&2"}, func(line string) {
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
		})
	if res.Code != 0 {
		t.Fatalf("exit %d: %s", res.Code, res.Stderr)
	}
	sort.Strings(lines)
	if !reflect.DeepEqual(lines, []string{"one", "two"}) {
		t.Fatalf("lines = %v", lines)
	}
}

func TestAuRunCmdStreamCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	res := auRunCmdStream(ctx, os.Environ(), "", time.Minute, []string{"sh", "-c", "sleep 30"}, nil)
	if !res.Canceled {
		t.Fatalf("expected canceled, got %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cancel took %s", elapsed)
	}
}

func TestAuRunCmdStreamHandlesCarriageReturn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	var lines []string
	var mu sync.Mutex
	res := auRunCmdStream(context.Background(), os.Environ(), "", 10*time.Second,
		[]string{"sh", "-c", `printf 'downloading 10%%\r'; sleep 0.2; printf 'downloading 100%%\n'`},
		func(line string) {
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
		})
	if res.Code != 0 {
		t.Fatalf("exit %d: %s", res.Code, res.Stderr)
	}
	want := []string{"downloading 10%", "downloading 100%"}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %v, want %v", lines, want)
	}
}

func TestCancelInstallAndBatch(t *testing.T) {
	h := &Host{installs: map[string]context.CancelFunc{}}
	canceled := false
	if !h.beginInstall("codebuddy", func() { canceled = true }) {
		t.Fatal("expected beginInstall to succeed")
	}
	if h.beginInstall("codebuddy", func() {}) {
		t.Fatal("expected duplicate beginInstall to fail")
	}
	if !h.cancelInstall("codebuddy") || !canceled {
		t.Fatal("expected cancelInstall to trigger cancel func")
	}
	h.endInstall("codebuddy")

	batchCanceled := false
	if !h.beginInstall("", func() { batchCanceled = true }) {
		t.Fatal("expected batch beginInstall to succeed")
	}
	if !h.cancelInstall("") || !batchCanceled {
		t.Fatal("expected empty agentID to cancel batch op")
	}
	h.endInstall("")

	allCanceled := 0
	h.beginInstall("codex", func() { allCanceled++ })
	h.beginInstall("claude-code", func() { allCanceled++ })
	h.cancelAllInstalls()
	if allCanceled != 2 {
		t.Fatalf("allCanceled = %d, want 2", allCanceled)
	}
}

func TestExtractErrorSummary(t *testing.T) {
	miseStderr := "mise by @jdx - resolving 15 tools\n" +
		"mise ██████████ 1/1 · installed 0 tools · 1 failed in 52.3s\n" +
		"\x1b[31mmise ERROR Failed to install npm:@deepseek-ai/dsh@0.2.3-alpha.3: stream error\x1b[0m\n" +
		"mise ERROR Version: 2026.10.17 windows-x64 (2026-10-21)\n" +
		"mise ERROR Run with --verbose or MISE_VERBOSE=1 for more information\n"
	got := auExtractErrorSummary(miseStderr, "", 1)
	want := "mise ERROR Failed to install npm:@deepseek-ai/dsh@0.2.3-alpha.3: stream error"
	if got != want {
		t.Fatalf("mise summary = %q, want %q", got, want)
	}

	npmStderr := "npm http fetch GET 200 https://registry.npmjs.org/foo\n" +
		"npm error code ECONNRESET\n" +
		"npm error A complete log of this run can be found in: /tmp/log\n"
	if got := auExtractErrorSummary(npmStderr, "", 1); got != "npm error code ECONNRESET" {
		t.Fatalf("npm summary = %q", got)
	}

	if got := auExtractErrorSummary("", "", 2); got != "退出码 2" {
		t.Fatalf("empty summary = %q, want 退出码 2", got)
	}
}
