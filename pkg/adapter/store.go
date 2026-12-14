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

// SessionFileKey derives a collision-free, lowercase (case-insensitive-FS safe)
// filename stem for persisting ev inside SessionsDir. It prioritizes the
// canonical full-length, case-sensitive logical session key (source + session_id)
// so threads sharing a terminal pane, differing after char 64, differing by
// trailing punctuation, or differing only by case on APFS never collide.
func SessionFileKey(ev Event) string {
	// 1. Canonical logical session key (source + full untruncated session_id).
	sk := ev.SessionKey
	if !IsValidSessionKey(sk) {
		sk = CanonicalLogicalSessionKey(ev.Source, ev.SessionID)
	}
	if IsValidSessionKey(sk) {
		// "lsid:<src>:<32hex>" -> "lsid_<src>_<32hex>" (all lowercase ASCII).
		return strings.ReplaceAll(sk, ":", "_")
	}

	// 2. Fallback: valid terminal session ID (case-insensitive UUID).
	if !ev.TerminalSessionIDInvalid && IsValidTerminalSessionID(ev.TerminalSessionID) {
		sum := sha256.Sum256([]byte("tsid\x00" + strings.ToLower(ev.TerminalSessionID)))
		return fmt.Sprintf("tsid_%x", sum[:16])
	}

	// 3. Fallback: valid terminal TTY.
	if !ev.TerminalTTYInvalid && IsValidTerminalTTY(ev.TerminalTTY) {
		sum := sha256.Sum256([]byte("tty\x00" + ev.TerminalTTY))
		return fmt.Sprintf("tty_%x", sum[:16])
	}

	// 4. Fallback: host PID.
	if ev.HostPID > 0 {
		return fmt.Sprintf("pid-%d", ev.HostPID)
	}
	return ""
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
