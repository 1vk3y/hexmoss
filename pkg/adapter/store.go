package adapter

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnvStatePath allows overriding the default state file path across hooks and watchers.
const EnvStatePath = "HEXMOSS_STATE"

// MaxStateFileBytes protects `hexmoss watch` from reading oversized files.
const MaxStateFileBytes = 64 * 1024

// DefaultStatePath resolves the shared state file location:
//  1. $HEXMOSS_STATE (if set)
//  2. $XDG_CACHE_HOME/hexmoss/state.json (if set)
//  3. ~/.cache/hexmoss/state.json
//  4. <os.TempDir>/hexmoss-state.json (fallback)
func DefaultStatePath() string {
	if env := strings.TrimSpace(os.Getenv(EnvStatePath)); env != "" {
		return env
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, "hexmoss", "state.json")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".cache", "hexmoss", "state.json")
	}
	return filepath.Join(os.TempDir(), "hexmoss-state.json")
}

// ReadEvent reads and sanitizes a canonical Event from path (also accepting raw
// agy/claude/gemini/codex JSON snapshots if a user writes them directly).
func ReadEvent(path string) (Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return Event{}, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxStateFileBytes+1))
	if err != nil {
		return Event{}, fmt.Errorf("read state file: %w", err)
	}
	if len(data) > MaxStateFileBytes {
		return Event{}, fmt.Errorf("state file exceeds %d bytes", MaxStateFileBytes)
	}

	// Fast path: canonical Event emitted by `hexmoss emit`.
	var ev Event
	if err := json.Unmarshal(data, &ev); err == nil && ev.Version > 0 && ev.State.IsValid() {
		ev.Sanitize()
		return ev, nil
	}

	// Fallback: normalize raw CLI snapshot/hook JSON directly.
	info, statErr := f.Stat()
	var ts = ev.UpdatedAt
	if statErr == nil {
		ts = info.ModTime().UTC()
	}
	return Normalize(SourceAuto, data, ts)
}

// SessionsDir returns the per-session state directory adjacent to statePath
// (e.g. ~/.cache/hexmoss/sessions) used by multi-session overlays so concurrent
// AI CLI tabs/windows never clobber one another.
func SessionsDir(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "sessions")
}

// SessionFileKey derives a safe, stable filename stem for persisting ev inside
// SessionsDir, prioritizing logical session identity (source + session_id) so
// multiple threads sharing one terminal pane never clobber one another, then
// falling back to terminal session ID -> TTY -> host PID.
func SessionFileKey(ev Event) string {
	var kind, raw string
	if sid := strings.TrimSpace(ev.SessionID); sid != "" {
		src := strings.ToLower(strings.TrimSpace(string(ev.Source)))
		if src == "" {
			src = string(SourceGeneric)
		}
		kind = src
		raw = sid
	} else if tsid := strings.TrimSpace(ev.TerminalSessionID); tsid != "" {
		kind = "term"
		raw = tsid
	} else if tty := strings.TrimSpace(ev.TerminalTTY); tty != "" {
		kind = "tty"
		raw = tty
	} else if ev.HostPID > 0 {
		return fmt.Sprintf("pid-%d", ev.HostPID)
	} else {
		return ""
	}
	return sanitizeSessionFileKey(kind, raw)
}

func sanitizeSessionFileKey(kind, raw string) string {
	full := kind + "__" + raw
	var b strings.Builder
	needsHash := false
	for _, r := range full {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			if b.Len() < 52 {
				b.WriteRune(r)
			} else {
				needsHash = true
			}
		} else {
			needsHash = true
			if b.Len() < 52 {
				b.WriteByte('_')
			}
		}
	}
	stem := strings.Trim(b.String(), "_-")
	if stem == "" {
		needsHash = true
		stem = "session"
	}
	if needsHash {
		sum := sha256.Sum256([]byte(kind + "\x00" + raw))
		return fmt.Sprintf("%s_%x", stem, sum[:4])
	}
	return stem
}

// WriteEventAtomic persists ev to path using write-temp + rename so concurrent
// `hexmoss watch` readers never observe partial or truncated JSON. When ev
// carries a session or terminal identifier, it also mirrors an isolated copy
// into `<dir>/sessions/<key>.json` for multi-window/tab overlays.
func WriteEventAtomic(path string, ev Event) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("state file path is empty")
	}
	ev.Sanitize()

	sessionKey := SessionFileKey(ev)
	sessionPath := ""
	if sessionKey != "" {
		sessionPath = filepath.Join(SessionsDir(path), sessionKey+".json")
	}

	// Reconcile edge-triggered subagent deltas with existing state if present,
	// preferring the isolated per-session file when available.
	if ev.subagentDelta != 0 {
		prevPath := path
		if sessionPath != "" {
			if _, err := os.Stat(sessionPath); err == nil {
				prevPath = sessionPath
			}
		}
		if prev, err := ReadEvent(prevPath); err == nil {
			ev = ev.MergeWithPrevious(&prev)
		}
	}

	if err := writeEventFileAtomic(path, ev); err != nil {
		return err
	}
	if sessionPath != "" {
		// Best-effort mirror & lazy cleanup of >24h orphaned session files.
		_ = writeEventFileAtomic(sessionPath, ev)
		pruneStaleSessions(SessionsDir(path), 24*time.Hour)
	}
	return nil
}

func writeEventFileAtomic(path string, ev Event) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create state dir %s: %w", dir, err)
	}

	payload, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("chmod temp state file: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("rename state file: %w", err)
	}
	return nil
}

func pruneStaleSessions(dir string, maxAge time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= 16 {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if info, err := entry.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}
