package sprite

import (
	"fmt"
	"strings"
)

// CommandAction identifies the state transition produced by a `/buddy` slash command.
type CommandAction string

const (
	ActionNone      CommandAction = "none"
	ActionEnable    CommandAction = "enable"
	ActionDisable   CommandAction = "disable"
	ActionSwitch    CommandAction = "switch"
	ActionList      CommandAction = "list"
	ActionDemoStart CommandAction = "demo_start"
	ActionDemoStop  CommandAction = "demo_stop"
	ActionError     CommandAction = "error"
)

// CommandResult captures the outcome and user-facing output of a `/buddy` command.
type CommandResult struct {
	Handled     bool
	Action      CommandAction
	Message     string
	Suggestions []string
	Err         error
}

// IsBuddyCommand reports whether input is a `/buddy` slash command.
func IsBuddyCommand(input string) bool {
	fields := strings.Fields(strings.TrimSpace(input))
	if len(fields) == 0 {
		return false
	}
	return strings.EqualFold(fields[0], "/buddy")
}

// ExecuteCommand parses and executes `/buddy` slash commands against engine:
//   - `/buddy`          -> enable Terminal Buddy (default "monster" or last-used theme)
//   - `/buddy <theme>`  -> switch to <theme> and enable (or suggest close matches on typos)
//   - `/buddy list`     -> list built-in and local custom themes
//   - `/buddy demo`     -> toggle demo carousel mode
//   - `/buddy off`      -> disable Terminal Buddy
func ExecuteCommand(engine *Engine, input string) CommandResult {
	fields := strings.Fields(strings.TrimSpace(input))
	if len(fields) == 0 || !strings.EqualFold(fields[0], "/buddy") {
		return CommandResult{Handled: false, Action: ActionNone}
	}
	if engine == nil {
		err := fmt.Errorf("terminal buddy engine is nil")
		return CommandResult{
			Handled: true,
			Action:  ActionError,
			Message: err.Error(),
			Err:     err,
		}
	}

	if len(fields) == 1 {
		engine.SetEnabled(true)
		t := engine.ActiveTheme()
		name := engine.ActiveThemeName()
		display := name
		if t != nil {
			name = t.Name
			display = t.DisplayName
		}
		return CommandResult{
			Handled: true,
			Action:  ActionEnable,
			Message: fmt.Sprintf("Terminal Buddy enabled (%s — %s). Use /buddy list to switch themes or /buddy off to hide.", name, display),
		}
	}

	sub := strings.ToLower(fields[1])
	switch sub {
	case "off", "disable", "hide":
		engine.SetEnabled(false)
		return CommandResult{
			Handled: true,
			Action:  ActionDisable,
			Message: "Terminal Buddy disabled. Run /buddy to re-enable.",
		}

	case "on", "enable":
		engine.SetEnabled(true)
		t := engine.ActiveTheme()
		name := engine.ActiveThemeName()
		display := name
		if t != nil {
			name = t.Name
			display = t.DisplayName
		}
		return CommandResult{
			Handled: true,
			Action:  ActionEnable,
			Message: fmt.Sprintf("Terminal Buddy enabled (%s — %s).", name, display),
		}

	case "list", "ls":
		return CommandResult{
			Handled: true,
			Action:  ActionList,
			Message: FormatThemeList(engine),
		}

	case "demo":
		var demoOn bool
		if len(fields) >= 3 {
			switch strings.ToLower(fields[2]) {
			case "on", "start":
				engine.SetDemoMode(true)
				demoOn = true
			case "off", "stop":
				engine.SetDemoMode(false)
				demoOn = false
			default:
				demoOn = engine.ToggleDemoMode()
			}
		} else {
			demoOn = engine.ToggleDemoMode()
		}
		if demoOn {
			return CommandResult{
				Handled: true,
				Action:  ActionDemoStart,
				Message: "Terminal Buddy demo carousel started (cycling all themes and states). Run /buddy demo again or /buddy <theme> to stop.",
			}
		}
		return CommandResult{
			Handled: true,
			Action:  ActionDemoStop,
			Message: fmt.Sprintf("Terminal Buddy demo carousel stopped (restored theme %q).", engine.ActiveThemeName()),
		}

	default:
		if len(fields) > 2 {
			err := fmt.Errorf("unexpected extra arguments for /buddy %s", fields[1])
			return CommandResult{
				Handled: true,
				Action:  ActionError,
				Message: fmt.Sprintf("Usage: /buddy [theme | list | demo | off] (got extra arguments after %q).", fields[1]),
				Err:     err,
			}
		}
		return switchThemeCommand(engine, fields[1])
	}
}

func switchThemeCommand(engine *Engine, rawName string) CommandResult {
	t, err := engine.SelectTheme(rawName)
	if err == nil {
		engine.SetEnabled(true)
		return CommandResult{
			Handled: true,
			Action:  ActionSwitch,
			Message: fmt.Sprintf("Terminal Buddy switched to %q (%s).", t.Name, t.DisplayName),
		}
	}

	suggestions := engine.Registry().Suggest(rawName, 3)
	msg := FormatUnknownThemeMessage(rawName, suggestions)
	return CommandResult{
		Handled:     true,
		Action:      ActionError,
		Message:     msg,
		Suggestions: suggestions,
		Err:         err,
	}
}

// FormatUnknownThemeMessage builds a helpful error message with fuzzy spelling
// suggestions and custom theme directory hints (never triggering AI generation).
func FormatUnknownThemeMessage(query string, suggestions []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Unknown theme %q.", query)
	if len(suggestions) == 1 {
		fmt.Fprintf(&b, " Did you mean %q?", suggestions[0])
	} else if len(suggestions) > 1 {
		quoted := make([]string, len(suggestions))
		for i, s := range suggestions {
			quoted[i] = fmt.Sprintf("%q", s)
		}
		fmt.Fprintf(&b, " Did you mean %s?", strings.Join(quoted, " or "))
	}
	b.WriteString(" Run /buddy list to see available themes, or place custom JSON files in ~/.gemini/antigravity-cli/buddies/ (or ~/.config/agy/buddies/).")
	return b.String()
}

// FormatThemeList returns a clean multi-line listing of built-in and custom themes,
// marking the currently active theme.
func FormatThemeList(engine *Engine) string {
	themes := engine.Registry().List()
	active := engine.ActiveThemeName()
	enabled := engine.Enabled()

	var builtins []*Theme
	var customs []*Theme
	for _, t := range themes {
		if t.Source == SourceCustom {
			customs = append(customs, t)
		} else {
			builtins = append(builtins, t)
		}
	}

	var b strings.Builder
	status := "disabled"
	if enabled {
		status = "enabled"
		if engine.DemoMode() {
			status = "demo carousel"
		}
	}
	fmt.Fprintf(&b, "Terminal Buddy themes (%s):\n", status)
	b.WriteString("  Built-in:\n")
	for _, t := range builtins {
		marker := " "
		if t.Name == active {
			if enabled {
				marker = "*"
			} else {
				marker = "-"
			}
		}
		fmt.Fprintf(&b, "    %s %-10s %s (%dx%d)\n", marker, t.Name, t.DisplayName, t.Width, t.Height)
	}

	if len(customs) > 0 {
		b.WriteString("  Custom:\n")
		for _, t := range customs {
			marker := " "
			if t.Name == active {
				if enabled {
					marker = "*"
				} else {
					marker = "-"
				}
			}
			fmt.Fprintf(&b, "    %s %-10s %s (%dx%d)\n", marker, t.Name, t.DisplayName, t.Width, t.Height)
		}
	} else {
		b.WriteString("  Custom: (none — add *.json in ~/.gemini/antigravity-cli/buddies/ or ~/.config/agy/buddies/)\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// ParseBuddyFlag extracts a `--buddy <theme>` or `--buddy=<theme>` startup flag
// from CLI arguments, returning the requested theme name, whether the flag was
// supplied, and the remaining arguments.
func ParseBuddyFlag(args []string) (theme string, enabled bool, remaining []string, err error) {
	remaining = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			remaining = append(remaining, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "--buddy=") {
			val := strings.TrimSpace(strings.TrimPrefix(arg, "--buddy="))
			if val == "" {
				return "", false, nil, fmt.Errorf("--buddy requires a theme name")
			}
			theme = val
			enabled = true
			continue
		}
		if strings.HasPrefix(arg, "-buddy=") {
			val := strings.TrimSpace(strings.TrimPrefix(arg, "-buddy="))
			if val == "" {
				return "", false, nil, fmt.Errorf("-buddy requires a theme name")
			}
			theme = val
			enabled = true
			continue
		}
		if arg == "--buddy" || arg == "-buddy" {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return "", false, nil, fmt.Errorf("%s requires a theme name", arg)
			}
			theme = strings.TrimSpace(args[i+1])
			enabled = true
			i++
			continue
		}
		remaining = append(remaining, arg)
	}
	return theme, enabled, remaining, nil
}

// ApplyStartupFlag applies a parsed `--buddy <theme>` flag to engine.
// Passing "off" keeps Terminal Buddy disabled; passing "demo" starts demo mode.
func ApplyStartupFlag(engine *Engine, themeFlag string) CommandResult {
	trimmed := strings.TrimSpace(themeFlag)
	if trimmed == "" {
		return CommandResult{Handled: false, Action: ActionNone}
	}
	return ExecuteCommand(engine, "/buddy "+trimmed)
}
