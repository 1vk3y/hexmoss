package adapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// TerminalContext captures the terminal emulator, session/pane identity, TTY,
// and long-lived host AI CLI PID inherited when `hexmoss emit` runs inside a
// hook or `title` command.
type TerminalContext struct {
	Program   string
	SessionID string
	TTY       string
	HostPID   int
}

// DetectTerminalContext inspects standard terminal environment variables and
// (on Unix) walks up past transient wrapper shells (`sh -c`) to find the
// enclosing Agent CLI process PID and controlling TTY.
func DetectTerminalContext() TerminalContext {
	ctx := TerminalContext{
		Program:   detectTerminalProgram(),
		SessionID: detectTerminalSessionID(),
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if os.Getenv("HEXMOSS_NO_HOST_DETECT") == "" {
			ctx.HostPID, ctx.TTY = detectHostProcessAndTTY(os.Getppid())
		}
	}
	return ctx
}

func detectTerminalProgram() string {
	if tp := strings.TrimSpace(os.Getenv("TERM_PROGRAM")); tp != "" {
		return tp
	}
	switch {
	case strings.TrimSpace(os.Getenv("ITERM_SESSION_ID")) != "":
		return "iTerm.app"
	case strings.TrimSpace(os.Getenv("KITTY_WINDOW_ID")) != "":
		return "kitty"
	case strings.TrimSpace(os.Getenv("WEZTERM_PANE")) != "":
		return "WezTerm"
	case strings.TrimSpace(os.Getenv("ALACRITTY_WINDOW_ID")) != "":
		return "Alacritty"
	case strings.TrimSpace(os.Getenv("GHOSTTY_RESOURCES_DIR")) != "":
		return "ghostty"
	default:
		return ""
	}
}

func detectTerminalSessionID() string {
	if raw := strings.TrimSpace(os.Getenv("ITERM_SESSION_ID")); raw != "" {
		return ParseITermSessionUUID(raw)
	}
	for _, key := range []string{"TERM_SESSION_ID", "WEZTERM_PANE", "KITTY_WINDOW_ID", "TMUX_PANE"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

// ParseITermSessionUUID extracts the unique session UUID from an iTerm2
// ITERM_SESSION_ID value such as "w0t8p0:39488D3A-1E0B-4D12-89B5-F6DAC90F255C".
func ParseITermSessionUUID(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, ":"); idx >= 0 && idx+1 < len(s) {
		return strings.TrimSpace(s[idx+1:])
	}
	return s
}

func normalizeTTY(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" || t == "?" || t == "??" {
		return ""
	}
	if strings.HasPrefix(t, "/dev/") {
		return t
	}
	return "/dev/" + t
}

func isWrapperShell(comm string) bool {
	base := strings.ToLower(strings.TrimLeft(filepath.Base(strings.TrimSpace(comm)), "-"))
	switch base {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh", "env", "timeout":
		return true
	default:
		return false
	}
}

func isBoundaryProcess(comm string) bool {
	base := strings.ToLower(strings.TrimLeft(filepath.Base(strings.TrimSpace(comm)), "-"))
	if strings.HasPrefix(base, "itermserver") || strings.HasPrefix(base, "iterm2") {
		return true
	}
	switch base {
	case "login", "launchd", "systemd", "init", "sshd", "tmux", "screen", "terminal", "ghostty", "wezterm-gui", "kitty", "alacritty":
		return true
	default:
		return false
	}
}

type psProcInfo struct {
	PPID int
	TTY  string
	Comm string
}

func parsePSLine(line string) (psProcInfo, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 3 {
		return psProcInfo{}, false
	}
	ppid, err := strconv.Atoi(fields[0])
	if err != nil {
		return psProcInfo{}, false
	}
	return psProcInfo{
		PPID: ppid,
		TTY:  normalizeTTY(fields[1]),
		Comm: strings.Join(fields[2:], " "),
	}, true
}

// detectHostProcessAndTTY walks up from startPID past transient wrapper shells
// (`sh -c`) to locate the enclosing Agent CLI process (e.g. `agy`, `claude`,
// `codex`, `opencode`) and its controlling TTY.
func detectHostProcessAndTTY(startPID int) (int, string) {
	pid := startPID
	fallbackPID := 0
	fallbackTTY := ""

	for hop := 0; hop < 6 && pid > 1; hop++ {
		out, err := exec.Command("ps", "-o", "ppid=,tty=,comm=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			break
		}
		info, ok := parsePSLine(string(out))
		if !ok {
			break
		}
		if isBoundaryProcess(info.Comm) {
			break
		}
		if fallbackPID == 0 {
			fallbackPID = pid
			fallbackTTY = info.TTY
		} else if fallbackTTY == "" && info.TTY != "" {
			fallbackTTY = info.TTY
		}
		if !isWrapperShell(info.Comm) {
			tty := info.TTY
			if tty == "" {
				tty = fallbackTTY
			}
			return pid, tty
		}
		if info.PPID <= 1 || info.PPID == pid {
			break
		}
		pid = info.PPID
	}
	return fallbackPID, fallbackTTY
}
