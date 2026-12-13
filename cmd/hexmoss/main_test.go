package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func TestHexmossCLICommandsEndToEnd(t *testing.T) {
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
		strings.NewReader(`{"conversation_id":"c1","agent_state":"working","subagents":[{"status":"running"}],"model":{"display_name":"Gemini 4"},"workspace":{"current_dir":"/workspace/hexmoss"},"vcs":{"branch":"main"}}`),
		&out, &errBuf); code != 0 || !strings.Contains(out.String(), "⚡ agy · hexmoss") {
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
	out.Reset()
	if code := run([]string{"personality", "feisty", "--profile-file", profileFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "暴躁") {
		t.Fatalf("personality set failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"personality", "--profile-file", profileFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Feisty") {
		t.Fatalf("personality view failed (code=%d): %s %s", code, out.String(), errBuf.String())
	}

	// 4. list --json, preview --stage 2, init all, tmux --dry-run, version
	out.Reset()
	if code := run([]string{"list", "--json"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), `"astra"`) || !strings.Contains(out.String(), `"Starlynx"`) {
		t.Fatalf("list --json failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"preview", "astra", "--stage", "2"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "星猞") || !strings.Contains(out.String(), "▀") {
		t.Fatalf("preview stage 2 failed: %s %s", out.String(), errBuf.String())
	}
	out.Reset()
	if code := run([]string{"init", "all", "--state-file", stateFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "hexmoss emit --from opencode") {
		t.Fatalf("init all failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"tmux", "--dry-run", "--species", "pyro", "--width", "26"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "--species pyro") {
		t.Fatalf("tmux dry-run failed: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"version"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "hexmoss "+Version) {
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
	m.width = 36
	m.height = 20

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

func TestTradeCLIDemoAndThreeStepSignedFlow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NO_COLOR", "1")
	t.Setenv("HEXMOSS_FORGE_CONFIG", filepath.Join(dir, "alice-cfg", "forge.json"))

	profA := filepath.Join(dir, "alice-profile.json")
	profB := filepath.Join(dir, "bob-profile.json")
	tradesA := filepath.Join(dir, "trades-a")
	tradesB := filepath.Join(dir, "trades-b")
	packsA := filepath.Join(dir, "packs-a")
	packsB := filepath.Join(dir, "packs-b")

	// 1. Solo dry-run demo with --chroma
	var out, errBuf bytes.Buffer
	if code := run([]string{"trade", "demo", "--chroma", "--profile-file", profA, "--packs-dir", packsA, "--trades-dir", tradesA}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("trade demo failed (code=%d): err=%q out=%q", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), "棱彩异变觉醒") {
		t.Fatalf("expected chroma demo output, got %q", out.String())
	}

	// 2. Full 3-step CLI offer -> accept -> complete -> finish
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"trade", "offer", "--species", "astra", "--handle", "@alice", "--profile-file", profA, "--trades-dir", tradesA}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("trade offer failed: %s", errBuf.String())
	}
	var offerCode string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "HMO1.") {
			offerCode = strings.TrimSpace(line)
			break
		}
	}
	if offerCode == "" {
		t.Fatalf("missing HMO1 code in output: %q", out.String())
	}

	// Switch identity to Bob
	t.Setenv("HEXMOSS_FORGE_CONFIG", filepath.Join(dir, "bob-cfg", "forge.json"))
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"trade", "accept", offerCode, "--species", "pyro", "--handle", "@bob", "--profile-file", profB, "--trades-dir", tradesB}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("trade accept failed: %s", errBuf.String())
	}
	var acceptCode string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "HMA1.") {
			acceptCode = strings.TrimSpace(line)
			break
		}
	}
	if acceptCode == "" {
		t.Fatalf("missing HMA1 code in output: %q", out.String())
	}

	// Back to Alice: complete
	t.Setenv("HEXMOSS_FORGE_CONFIG", filepath.Join(dir, "alice-cfg", "forge.json"))
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"trade", "complete", acceptCode, "--profile-file", profA, "--trades-dir", tradesA, "--packs-dir", packsA}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("trade complete failed: %s", errBuf.String())
	}
	var finCode string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "HMF1.") {
			finCode = strings.TrimSpace(line)
			break
		}
	}
	if finCode == "" {
		t.Fatalf("missing HMF1 code in output: %q", out.String())
	}

	// Back to Bob: finish
	t.Setenv("HEXMOSS_FORGE_CONFIG", filepath.Join(dir, "bob-cfg", "forge.json"))
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"trade", "finish", finCode, "--profile-file", profB, "--trades-dir", tradesB, "--packs-dir", packsB}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("trade finish failed: %s", errBuf.String())
	}
	loadedB, err := growth.LoadProfile(profB)
	if err != nil || loadedB.ActiveSpecies != "astra" || loadedB.TotalTrades != 1 {
		t.Fatalf("unexpected Bob profile after finish: err=%v active=%q trades=%d", err, loadedB.ActiveSpecies, loadedB.TotalTrades)
	}
}

func TestDLCCLIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NO_COLOR", "1")
	dlcDir := filepath.Join(dir, "dlc")
	cfgFile := filepath.Join(dir, "config.json")
	profFile := filepath.Join(dir, "profile.json")
	t.Setenv(sprite.EnvDLCDir, dlcDir)
	t.Setenv("HEXMOSS_CONFIG", cfgFile)
	t.Setenv("HEXMOSS_PROFILE", profFile)

	// Build a minimal valid source DLC folder
	srcDLC := filepath.Join(dir, "src_insect")
	if err := os.MkdirAll(filepath.Join(srcDLC, "packs"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	manifestJSON := `{
  "id": "test_micro",
  "name": "Test Micro",
  "title_zh": "微虫测试",
  "title_en": "Test Micro",
  "version": "1.0.0",
  "author": "@1vk3y",
  "license": "CC-BY-4.0",
  "species_files": ["packs/micro_bug.json"],
  "progression_theme": {
    "id": "metamorphosis",
    "display_name": "蜕变羽化 / Metamorphosis",
    "nutrient_labels": {
      "compute": "甲壳算能",
      "craft": "工巧触角"
    },
    "tiers": [
      {"min_level": 1, "label_zh": "卵化期", "label_en": "Eggling"},
      {"min_level": 5, "label_zh": "若虫期", "label_en": "Nymph"}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(srcDLC, "dlc-manifest.json"), []byte(manifestJSON), 0644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	packJSON := `{
  "name": "micro_bug",
  "displayName": "微晶虫 (MicroBug)",
  "description": "Test cyber beetle",
  "element": "grass",
  "locomotion": "walker",
  "renderMode": "pixel",
  "width": 4,
  "height": 2,
  "palette": { ".": "transparent", "G": "#4CE0C5" },
  "states": {
    "idle": { "fps": 2, "frames": [{ "pixels": ["....", ".GG.", ".GG.", "...."] }] }
  }
}`
	if err := os.WriteFile(filepath.Join(srcDLC, "packs", "micro_bug.json"), []byte(packJSON), 0644); err != nil {
		t.Fatalf("write pack: %v", err)
	}

	var out, errBuf bytes.Buffer
	zipPath := filepath.Join(dir, "test_micro.hexmossdlc.zip")

	// 1. Pack
	if code := run([]string{"dlc", "pack", srcDLC, "--out", zipPath}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "test_micro") {
		t.Fatalf("dlc pack failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 2. Install
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"dlc", "install", zipPath, "--dlc-dir", dlcDir, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "micro_bug") {
		t.Fatalf("dlc install failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 3. List
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"dlc", "list", "--dlc-dir", dlcDir, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "微虫测试") {
		t.Fatalf("dlc list failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 4. Verify --builtin-only excludes DLC species
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"list", "--builtin-only", "--json"}, nil, &out, &errBuf); code != 0 || strings.Contains(out.String(), "micro_bug") {
		t.Fatalf("list --builtin-only leaked DLC species: code=%d", code)
	}

	// 5. Atlas --dlc filter + Lock select + Stats progression skin
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"atlas", "--dlc", "test_micro", "--profile-file", profFile, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "MicroBug") || strings.Contains(out.String(), "Starcat") {
		t.Fatalf("atlas --dlc failed (code=%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Level up micro_bug to Lv.5 in profile to test Nymph tier & custom nutrient label
	prof := growth.NewProfile()
	prof.ActiveSpecies = "micro_bug"
	sp := prof.EnsureSpecies("micro_bug")
	sp.Level = 5
	sp.TotalXP = 500
	if err := growth.SaveProfileAtomic(profFile, prof); err != nil {
		t.Fatalf("save profile: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"stats", "--profile-file", profFile, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("stats failed (code=%d): err=%q", code, errBuf.String())
	}
	statsStr := out.String()
	if !strings.Contains(statsStr, "若虫期") || !strings.Contains(statsStr, "甲壳算能") {
		t.Fatalf("expected metamorphosis tier & custom nutrient label in stats, got:\n%s", statsStr)
	}

	// 6. Disable -> Enable -> Remove (confirm profile XP/level stays intact!)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"dlc", "disable", "test_micro", "--dlc-dir", dlcDir, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("dlc disable failed: %s", errBuf.String())
	}
	out.Reset()
	if code := run([]string{"atlas", "--dlc", "test_micro", "--profile-file", profFile, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 || strings.Contains(out.String(), "MicroBug") {
		t.Fatalf("disabled DLC should not appear in atlas: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"dlc", "enable", "test_micro", "--dlc-dir", dlcDir, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("dlc enable failed: %s", errBuf.String())
	}
	out.Reset()
	if code := run([]string{"dlc", "remove", "test_micro", "--dlc-dir", dlcDir, "--config-file", cfgFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("dlc remove failed: %s", errBuf.String())
	}
	loadedProf, err := growth.LoadProfile(profFile)
	if err != nil || loadedProf.EnsureSpecies("micro_bug").Level != 5 || loadedProf.EnsureSpecies("micro_bug").TotalXP != 500 {
		t.Fatalf("expected profile XP/level to remain intact after DLC removal: %+v err=%v", loadedProf, err)
	}
}

func TestMovePositionalAfterFlagsAndEmitArgLimit(t *testing.T) {
	reordered := movePositionalAfterFlags([]string{"--name", "fox", "--", "-leading-dash-prompt"})
	want := "--name fox -- -leading-dash-prompt"
	if got := strings.Join(reordered, " "); got != want {
		t.Fatalf("movePositionalAfterFlags = %q, want %q", got, want)
	}

	// Emit argv payload exceeding MaxStateFileBytes must be rejected.
	var out, errBuf bytes.Buffer
	hugeArg := strings.Repeat("x", int(adapter.MaxStateFileBytes)+128)
	if code := run([]string{"emit", "--from", "opencode", "--state-file", filepath.Join(t.TempDir(), "s.json"), hugeArg}, nil, &out, &errBuf); code == 0 {
		t.Fatalf("expected oversized emit argv payload to fail")
	}
}

func TestForgeConfigProviderSwitchAndStartPreservesCorruptProfile(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "forge.json")
	keyPath := filepath.Join(tmp, "creator.key")
	var out, errBuf bytes.Buffer

	// Configure text provider with custom base URL, then switch text provider only.
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--provider", "openai", "--base-url", "https://custom-openai.example/v1"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config openai failed: %s", errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--provider", "anthropic", "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config switch to anthropic failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"base_url": "https://api.anthropic.com/v1"`) || strings.Contains(out.String(), "custom-openai.example") {
		t.Fatalf("expected text provider switch to clear old base_url, got:\n%s", out.String())
	}

	// Configure image provider with custom image base URL, then switch image provider only.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--image-provider", "gemini", "--image-base-url", "https://custom-gemini.example/v1beta"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config image gemini failed: %s", errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--image-provider", "openai", "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config switch image to openai failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"image_base_url": "https://api.openai.com/v1"`) || strings.Contains(out.String(), "custom-gemini.example") {
		t.Fatalf("expected image provider switch to clear old image_base_url, got:\n%s", out.String())
	}

	// `hexmoss start --pick pyro` must NOT clobber an unreadable/corrupt existing profile.json!
	corruptProf := filepath.Join(tmp, "corrupt-profile.json")
	origBytes := []byte("{corrupt-profile-sentinel")
	if err := os.WriteFile(corruptProf, origBytes, 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"start", "--pick", "pyro", "--profile-file", corruptProf, "--config-file", filepath.Join(tmp, "cfg.json")}, nil, &out, &errBuf); code == 0 {
		t.Fatalf("expected `hexmoss start` to fail on corrupt existing profile")
	}
	if got, _ := os.ReadFile(corruptProf); string(got) != string(origBytes) {
		t.Fatalf("corrupt profile was overwritten by `hexmoss start`: %q", string(got))
	}

	// Custom gateway with official OPENAI_API_KEY in env MUST NOT report ready or pick up OPENAI_API_KEY!
	t.Setenv("OPENAI_API_KEY", "sk-official-do-not-leak")
	t.Setenv("GEMINI_API_KEY", "AIza-official-do-not-leak")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--provider", "openai", "--base-url", "https://gateway.example.com/v1", "--image-provider", "gemini", "--image-base-url", "https://img-gw.example.com/v1beta", "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config custom gateway failed: %s", errBuf.String())
	}
	if strings.Contains(out.String(), "env:OPENAI_API_KEY") || strings.Contains(out.String(), "env:GEMINI_API_KEY") {
		t.Fatalf("custom gateway picked up official provider env var!\n%s", out.String())
	}

	// `hexmoss trade offer astra` (stray positional arg) MUST be rejected with helpful hint!
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"trade", "offer", "astra", "--profile-file", filepath.Join(tmp, "p.json"), "--trades-dir", filepath.Join(tmp, "tr")}, nil, &out, &errBuf); code != 2 || !strings.Contains(errBuf.String(), "--species astra") {
		t.Fatalf("expected `trade offer astra` exit 2 with --species hint, got code=%d stderr=%q", code, errBuf.String())
	}

	// R-01 & R-04 CLI regressions: slash-only "///" MUST fail with exit 2 (never clear to official),
	// and embedded passwords or query API keys MUST fail without echoing secrets!
	for _, tc := range []struct {
		flag   string
		val    string
		secret string
	}{
		{"--base-url", "///", ""},
		{"--image-base-url", "///", ""},
		{"--base-url", "", ""},
		{"--base-url", "   ", ""},
		{"--image-base-url", "", ""},
		{"--image-base-url", "   ", ""},
		{"--base-url", "https://user:TOP_SECRET_PASS@gw.example.com/v1", "TOP_SECRET_PASS"},
		{"--base-url", "https://gw.example.com/v1?api_key=QUERY_KEY_SECRET", "QUERY_KEY_SECRET"},
		{"--image-base-url", "https://gw.example.com/v1beta?key=IMG_QUERY_SECRET", "IMG_QUERY_SECRET"},
	} {
		out.Reset()
		errBuf.Reset()
		code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, tc.flag, tc.val}, nil, &out, &errBuf)
		if code != 2 {
			t.Fatalf("expected exit 2 for %s %q, got code=%d stdout=%q stderr=%q", tc.flag, tc.val, code, out.String(), errBuf.String())
		}
		if tc.secret != "" && (strings.Contains(errBuf.String(), tc.secret) || strings.Contains(out.String(), tc.secret)) {
			t.Fatalf("secret %q leaked into CLI output for %s: stdout=%q stderr=%q", tc.secret, tc.flag, out.String(), errBuf.String())
		}
	}

	// F-02 explicit `=` blank flag syntax (`--image-base-url=`) MUST also exit 2!
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", cfgPath, "--key", keyPath, "--image-base-url="}, nil, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for --image-base-url=, got code=%d stderr=%q", code, errBuf.String())
	}

	// F-04: Legacy forge.json with embedded password/query/fragment MUST be redacted in `--json` output,
	// and F-01: `--save-keychain` MUST reject the bad legacy config with exit 2 BEFORE prompting/touching Keychain!
	legacyDirtyCfg := filepath.Join(tmp, "legacy-dirty-forge.json")
	dirtyJSON := `{
  "version": 1,
  "provider": "openai",
  "base_url": "https://user:PASS123@gw.example.com/v1?api_key=QKEY456#FRAG789",
  "base_url_provider": "openai",
  "image_provider": "gemini",
  "image_base_url": "https://imguser:IMGPASS@img.example.com/v1beta?key=IMGKEY#IMGFRAG",
  "image_base_url_provider": "gemini"
}`
	if err := os.WriteFile(legacyDirtyCfg, []byte(dirtyJSON), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", legacyDirtyCfg, "--key", keyPath, "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("forge config --json on dirty legacy config failed: code=%d stderr=%q", code, errBuf.String())
	}
	for _, leak := range []string{"PASS123", "QKEY456", "FRAG789", "IMGPASS", "IMGKEY", "IMGFRAG"} {
		if strings.Contains(out.String(), leak) || strings.Contains(errBuf.String(), leak) {
			t.Fatalf("secret %q leaked in forge config --json output:\n%s", leak, out.String())
		}
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", legacyDirtyCfg, "--key", keyPath, "--save-keychain"}, strings.NewReader("ignored\n"), &out, &errBuf); code != 2 {
		t.Fatalf("expected --save-keychain on dirty legacy config to exit 2 before touching Keychain, got code=%d stderr=%q", code, errBuf.String())
	}

	// G-01 CLI regressions: all 5 mismatched-target / unknown-provider cases MUST exit 2
	// on BOTH --save-keychain AND --migrate-keychain, leaving config untouched!
	g01Cases := [][]string{
		{"--base-url", "https://api.openai.com/v1"},
		{"--provider", "openai", "--base-url", "https://api.anthropic.com/v1"},
		{"--image-provider", "openai", "--image-base-url", "https://openrouter.ai/api/v1"},
		{"--provider", "openaii"},
		{"--image-provider", "openaii"},
	}
	for _, extra := range g01Cases {
		for _, action := range []string{"--save-keychain", "--migrate-keychain"} {
			freshCfg := filepath.Join(tmp, "g01-empty.json")
			_ = os.Remove(freshCfg)
			argv := append([]string{"forge", "config", "--config", freshCfg, "--key", keyPath}, extra...)
			argv = append(argv, action)
			out.Reset()
			errBuf.Reset()
			if code := run(argv, strings.NewReader("sk-test-placeholder\n"), &out, &errBuf); code != 2 {
				t.Fatalf("G-01 case %v %s expected exit 2, got code=%d stdout=%q stderr=%q", extra, action, code, out.String(), errBuf.String())
			}
			if _, serr := os.Stat(freshCfg); !os.IsNotExist(serr) {
				t.Fatalf("G-01 rejected case %v %s should not have created config file", extra, action)
			}
		}
	}

	// G-02 CLI regression: broken base_url + explicit image_provider=openai -> `--json` reports
	// config_error with api_key_ready=false & image_api_key_ready=false and skips credential resolution!
	g02Cfg := filepath.Join(tmp, "g02-broken-text.json")
	if err := os.WriteFile(g02Cfg, []byte(`{"version":1,"provider":"openai","base_url":"///broken","base_url_provider":"openai","image_provider":"openai","use_keychain":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"forge", "config", "--config", g02Cfg, "--key", keyPath, "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("G-02 --json failed: code=%d stderr=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"config_error"`) ||
		!strings.Contains(out.String(), `"api_key_ready": false`) ||
		!strings.Contains(out.String(), `"image_api_key_ready": false`) {
		t.Fatalf("G-02 --json should surface config_error and skip credential resolution:\n%s", out.String())
	}

	// G-03 CLI regression: migrate-legacy MUST NOT block on destination FIFO forge.json
	// or follow destination symlink forge.json when source forge.json is absent!
	migRoot := filepath.Join(tmp, "g03-mig")
	xdgCfg := filepath.Join(migRoot, "cfg")
	xdgCache := filepath.Join(migRoot, "cache")
	_ = os.MkdirAll(filepath.Join(xdgCfg, "nyxo"), 0700)
	_ = os.MkdirAll(filepath.Join(xdgCfg, "hexmoss"), 0700)
	_ = os.MkdirAll(filepath.Join(xdgCache, "nyxo"), 0700)
	_ = os.WriteFile(filepath.Join(xdgCfg, "nyxo", "config.json"), []byte(`{"active_species":"astra"}`), 0600)
	fifoDst := filepath.Join(xdgCfg, "hexmoss", "forge.json")
	if err := syscall.Mkfifo(fifoDst, 0600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdgCfg)
	t.Setenv("XDG_CACHE_HOME", xdgCache)
	migDone := make(chan int, 1)
	go func() {
		var mOut, mErr bytes.Buffer
		migDone <- run([]string{"migrate-legacy"}, nil, &mOut, &mErr)
	}()
	select {
	case code := <-migDone:
		if code != 0 {
			t.Fatalf("migrate-legacy with absent source forge.json and FIFO dest returned %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("migrate-legacy blocked on pre-existing destination FIFO forge.json!")
	}

	// G-03 positive control: source forge.json with sensitive query parameter migrated under /var/folders
	// MUST emit a redacted warning (host visible, query token redacted) and preserve 0600 file!
	migSens := filepath.Join(tmp, "g03-sens")
	sensCfg := filepath.Join(migSens, "cfg")
	sensCache := filepath.Join(migSens, "cache")
	_ = os.MkdirAll(filepath.Join(sensCfg, "nyxo"), 0700)
	_ = os.MkdirAll(filepath.Join(sensCache, "nyxo"), 0700)
	_ = os.WriteFile(filepath.Join(sensCfg, "nyxo", "forge.json"),
		[]byte(`{"provider":"openai","base_url":"https://marker.example.invalid/v1?code=OFFLINE_TEST_MARKER"}`), 0600)
	t.Setenv("XDG_CONFIG_HOME", sensCfg)
	t.Setenv("XDG_CACHE_HOME", sensCache)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"migrate-legacy"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("migrate-legacy source-sensitive failed: code=%d stderr=%q", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "warning:") || !strings.Contains(errBuf.String(), "marker.example.invalid") {
		t.Fatalf("migrate-legacy source-sensitive should emit redacted warning with host, got stderr=%q", errBuf.String())
	}
	if strings.Contains(errBuf.String()+out.String(), "OFFLINE_TEST_MARKER") {
		t.Fatalf("migrate-legacy leaked query secret into output: stdout=%q stderr=%q", out.String(), errBuf.String())
	}
}
