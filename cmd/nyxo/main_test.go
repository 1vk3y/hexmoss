package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/1vk3y/nyxo/pkg/adapter"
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
