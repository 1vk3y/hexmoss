package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/1vk3y/nyxo/pkg/adapter"
	"github.com/1vk3y/nyxo/pkg/config"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

func TestNyxoCLICommandsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "state.json")
	profileFile := filepath.Join(dir, "profile.json")
	configFile := filepath.Join(dir, "config.json")

	// 1. config list / set / get / reset
	var out, errBuf bytes.Buffer
	if code := run([]string{"config", "list", "--config-file", configFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "avoid_text") || !strings.Contains(out.String(), "occlusion_sync") {
		t.Fatalf("config list failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"config", "set", "avoid_text", "false", "--config-file", configFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("config set failed: %s", errBuf.String())
	}
	out.Reset()
	if code := run([]string{"config", "get", "avoid_text", "--config-file", configFile}, nil, &out, &errBuf); code != 0 || strings.TrimSpace(out.String()) != "false" {
		t.Fatalf("config get = (%d, %q), want false", code, out.String())
	}
	out.Reset()
	if code := run([]string{"config", "reset", "--config-file", configFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("config reset failed: %s", errBuf.String())
	}

	// 2. emit claude + agy nested + gemini --json-ok + opencode
	out.Reset()
	if code := run([]string{"emit", "--from", "claude", "--state-file", stateFile}, strings.NewReader(`{"hook_event_name":"PermissionRequest","tool_name":"Bash"}`), &out, &errBuf); code != 0 {
		t.Fatalf("emit claude failed: %s", errBuf.String())
	}
	out.Reset()
	if code := run([]string{"emit", "--from", "agy", "--passthrough-title", "--state-file", stateFile},
		strings.NewReader(`{"conversation_id":"c1","agent_state":"working","subagents":[{"status":"running"}],"model":{"display_name":"Gemini 4"},"workspace":{"current_dir":"/workspace/nyxo"},"vcs":{"branch":"main"}}`),
		&out, &errBuf); code != 0 || !strings.Contains(out.String(), "⚡ agy · nyxo") {
		t.Fatalf("emit agy failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"emit", "--from", "gemini", "--json-ok", "--state-file", stateFile}, strings.NewReader(`{"hook_event_name":"BeforeTool","tool_name":"shell"}`), &out, &errBuf); code != 0 || out.String() != "{}\n" {
		t.Fatalf("emit gemini --json-ok failed: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"emit", "--from", "opencode", "--state-file", stateFile, `{"type":"permission.asked","properties":{"permission":"bash"}}`}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("emit opencode failed: %s", errBuf.String())
	}

	// 3. stats, atlas, lock
	out.Reset()
	if code := run([]string{"stats", "--profile-file", profileFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "星 / Cosmic") || !strings.Contains(out.String(), "Lv.2") {
		t.Fatalf("stats failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"atlas", "--profile-file", profileFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "#001") || !strings.Contains(out.String(), "火 / Flame") {
		t.Fatalf("atlas failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"lock", "--profile-file", profileFile, "--config-file", configFile, "--lock", "on"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "lock=true") {
		t.Fatalf("lock failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}

	// 4. list --json, preview --stage 2, init all, tmux --dry-run, version
	out.Reset()
	if code := run([]string{"list", "--json"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), `"astra"`) || !strings.Contains(out.String(), `"Volt"`) {
		t.Fatalf("list --json failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"preview", "astra", "--stage", "2"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "星电") || !strings.Contains(out.String(), "▀") {
		t.Fatalf("preview stage 2 failed: %s %s", out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"init", "all", "--state-file", stateFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "nyxo emit --from opencode") {
		t.Fatalf("init all failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"tmux", "--dry-run", "--species", "pyro", "--width", "26"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "--species pyro") {
		t.Fatalf("tmux dry-run failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"version"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "nyxo "+Version) {
		t.Fatalf("version failed: %s", out.String())
	}
}

func TestWatchModelHotkeysAndDecay(t *testing.T) {
	reg := sprite.NewRegistry()
	eng := sprite.NewEngine(reg)
	eng.SetEnabled(true)

	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m := newWatchModel(eng, "", 30*time.Second, false)
	m.nowFn = func() time.Time { return now }
	m.width = 28
	m.height = 14

	if v := m.View(); !strings.Contains(v, "▀") {
		t.Fatalf("expected half-block sprite in watch view")
	}
	ev := adapter.Event{Version: adapter.SchemaVersion, Source: adapter.SourceClaude, State: sprite.StateWorking, Label: "go test", UpdatedAt: now}
	updated, _ := m.Update(watchPollMsg{modTime: now, ev: &ev, changed: true})
	m = updated.(watchModel)
	if eng.State() != sprite.StateWorking {
		t.Fatalf("expected working state")
	}
	now = now.Add(40 * time.Second)
	updated, _ = m.Update(watchTickMsg(now))
	m = updated.(watchModel)
	if eng.State() != sprite.StateIdle {
		t.Fatalf("expected stale decay to idle")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = updated.(watchModel)
	if eng.ActiveThemeName() != "pyro" {
		t.Fatalf("expected 't' to switch to pyro, got %q", eng.ActiveThemeName())
	}
}

func TestConfigTUIInteractiveToggleAndPersist(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	var buf bytes.Buffer
	m := newConfigTUIModel(cfgPath, config.DefaultConfig(), []string{"astra", "pyro"}, &buf)
	if !strings.Contains(m.View(), "Interactive Settings") {
		t.Fatalf("expected Interactive Settings header in TUI view")
	}

	// Row 0 is active_species: right arrow switches astra -> pyro and saves.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = updated.(configTUIModel)
	if m.cfg.ActiveSpecies != "pyro" {
		t.Fatalf("expected active_species=pyro, got %q", m.cfg.ActiveSpecies)
	}

	// Move down to row 2 (terminal_only) and press space -> false.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = updated.(configTUIModel)
	if m.cfg.TerminalOnly != false {
		t.Fatalf("expected terminal_only=false after space toggle")
	}

	// Press 'r' -> reset to defaults.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = updated.(configTUIModel)
	if m.cfg.ActiveSpecies != "astra" || !m.cfg.TerminalOnly {
		t.Fatalf("expected reset to defaults, got species=%q terminal_only=%v", m.cfg.ActiveSpecies, m.cfg.TerminalOnly)
	}
}

func TestStartAndHatchCLIFlow(t *testing.T) {
	dir := t.TempDir()
	profileFile := filepath.Join(dir, "profile.json")
	configFile := filepath.Join(dir, "config.json")
	var out, errBuf bytes.Buffer

	// 1. Pick grass starter sylva non-interactively
	if code := run([]string{"start", "--pick", "sylva", "--profile-file", profileFile, "--config-file", configFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Sylva") {
		t.Fatalf("start --pick sylva failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 2. Adopt mystery egg in --fast demo mode
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"start", "--pick", "egg_pulse", "--fast", "--profile-file", profileFile, "--config-file", configFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Pulse Egg") {
		t.Fatalf("start --pick egg_pulse failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 3. Inspect hatch progress (should show incubation card, not ready yet)
	out.Reset()
	if code := run([]string{"hatch", "--profile-file", profileFile, "--config-file", configFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "陪伴时长") {
		t.Fatalf("hatch status failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 4. Test startTUIModel navigation across 3 starters + 3 eggs
	reg := sprite.NewRegistry()
	m := newStartTUIModel(reg, profileFile, configFile, false, sprite.ColorSchemeDark, &out)
	if len(m.options) != 6 {
		t.Fatalf("expected 6 start options (3 starters + 3 eggs), got %d", len(m.options))
	}
	if !strings.Contains(m.View(), "Mystery Egg") && !strings.Contains(m.View(), "御三家") {
		t.Fatalf("unexpected startTUIModel view")
	}
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	u, _ = u.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	u, _ = u.Update(tea.KeyMsg{Type: tea.KeyEnter})
	fm := u.(startTUIModel)
	if fm.chosen == nil || fm.chosen.theme.Name != "pyro" || !fm.fastDemo {
		t.Fatalf("unexpected TUI choice: chosen=%v fast=%v", fm.chosen, fm.fastDemo)
	}
}

func TestNicknameCLI(t *testing.T) {
	dir := t.TempDir()
	profileFile := filepath.Join(dir, "profile.json")
	var out, errBuf bytes.Buffer

	// Set valid nickname
	if code := run([]string{"nickname", "--profile", profileFile, "--species", "pyro", "小火·01"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "小火·01") {
		t.Fatalf("set valid nickname failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Reject emoji / overflow
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"nickname", "--profile", profileFile, "--species", "pyro", "🔥超长昵称测试一下"}, nil, &out, &errBuf); code == 0 {
		t.Fatalf("expected error for emoji/overflow nickname, got code=0 out=%q", out.String())
	}

	// Clear nickname
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"nickname", "--profile", profileFile, "--species", "pyro", "--clear"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "已恢复默认名称") {
		t.Fatalf("clear nickname failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestForgeConfigAndEvolveCLI(t *testing.T) {
	dir := t.TempDir()
	forgeCfg := filepath.Join(dir, "forge.json")
	keyFile := filepath.Join(dir, "creator.key")
	var out, errBuf bytes.Buffer

	// 1. Configure BYOK provider + creator handle/tag + Ed25519 identity
	if code := run([]string{
		"forge", "config",
		"--config", forgeCfg,
		"--key", keyFile,
		"--provider", "gemini",
		"--model", "gemini-2.5-flash",
		"--handle", "@1vk3y",
		"--tag", "CyberLab",
		"--size", "32x32",
	}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "@1vk3y") || !strings.Contains(out.String(), "32x32") {
		t.Fatalf("forge config failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 2. Verify manual evolution confirmation CLI
	profFile := filepath.Join(dir, "profile.json")
	reg := sprite.NewRegistry()
	astra, _ := reg.Get("astra")
	prof := growth.NewProfile()
	sp := prof.EnsureSpecies("astra")
	growth.ApplyXP(prof, sp, 1500, astra, time.Now())
	if sp.PendingEvolutionStage != 2 || sp.Stage != 1 {
		t.Fatalf("expected pending evolution to stage 2, got stage=%d pending=%d", sp.Stage, sp.PendingEvolutionStage)
	}
	if err := growth.SaveProfileAtomic(profFile, prof); err != nil {
		t.Fatalf("save profile: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"evolve", "--profile", profFile, "--species", "astra"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "进化仪式完成") {
		t.Fatalf("evolve cmd failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}
}
