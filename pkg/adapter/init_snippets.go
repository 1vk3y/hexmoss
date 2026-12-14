package adapter

import (
	"fmt"
	"strings"
)

// InitSnippet returns a copy-paste integration snippet and setup guide for
// wiring the requested AI CLI into `hexmoss emit` -> `hexmoss watch`.
func InitSnippet(source Source, statePath string) (string, error) {
	if strings.TrimSpace(statePath) == "" {
		statePath = DefaultStatePath()
	}
	switch source {
	case SourceAgy:
		return fmt.Sprintf(`# Antigravity CLI (agy) — Zero statusLine impact!
# Add to ~/.gemini/antigravity-cli/settings.json under "title":
{
  "title": {
    "enabled": true,
    "type": "command",
    "command": "hexmoss emit --from agy --passthrough-title --quiet"
  }
}

# Then open a narrow companion pane (inside tmux):
hexmoss tmux --species astra
# Or in any split terminal (Ghostty / iTerm2 / WezTerm / Zellij):
hexmoss watch --species astra
# State file: %s
`, statePath), nil

	case SourceClaude:
		return fmt.Sprintf(`# Claude Code — Merge into ~/.claude/settings.json under "hooks":
{
  "hooks": {
    "UserPromptSubmit":   [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "PreToolUse":         [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "PostToolUse":        [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "PostToolUseFailure": [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "PermissionRequest":  [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "Notification":       [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "SubagentStart":      [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "SubagentStop":       [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "StopFailure":        [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }],
    "Stop":               [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from claude --quiet" }] }]
  }
}

# Launch the companion pane:
hexmoss watch --species astra
# State file: %s
`, statePath), nil

	case SourceGemini:
		return fmt.Sprintf(`# Gemini CLI — Merge into ~/.gemini/settings.json under "hooks":
# (--json-ok prints "{}" to stdout to satisfy Gemini CLI's strict JSON hook rule)
{
  "hooks": {
    "BeforeAgent":  [{ "hooks": [{ "type": "command", "command": "hexmoss emit --from gemini --json-ok --quiet" }] }],
    "BeforeTool":   [{ "matcher": "*", "hooks": [{ "type": "command", "command": "hexmoss emit --from gemini --json-ok --quiet" }] }],
    "AfterTool":    [{ "matcher": "*", "hooks": [{ "type": "command", "command": "hexmoss emit --from gemini --json-ok --quiet" }] }],
    "Notification": [{ "hooks": [{ "type": "command", "command": "hexmoss emit --from gemini --json-ok --quiet" }] }],
    "AfterAgent":   [{ "hooks": [{ "type": "command", "command": "hexmoss emit --from gemini --json-ok --quiet" }] }]
  }
}

# Launch the companion pane:
hexmoss watch --species pyro
# State file: %s
`, statePath), nil

	case SourceCodex:
		return fmt.Sprintf(`# OpenAI Codex CLI — Recommended: modern lifecycle hooks (~/.codex/hooks.json)
# (After saving, open Codex and approve the hook in /hooks if prompted.)
{
  "hooks": {
    "UserPromptSubmit":  [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from codex --quiet" }] }],
    "PreToolUse":        [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from codex --quiet" }] }],
    "PostToolUse":       [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from codex --quiet" }] }],
    "PermissionRequest": [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from codex --quiet" }] }],
    "Stop":              [{ "matcher": "", "hooks": [{ "type": "command", "command": "hexmoss emit --from codex --quiet" }] }]
  }
}

# Legacy fallback (turn-complete only, place near top of ~/.codex/config.toml):
# notify = ["hexmoss", "emit", "--from", "codex", "--quiet"]

# Launch the companion pane:
hexmoss watch --species astra
# State file: %s
`, statePath), nil

	case SourceOpenCode:
		return fmt.Sprintf(`# OpenCode — Save as ~/.config/opencode/plugins/hexmoss.ts (or .opencode/plugins/hexmoss.ts):
import type { Plugin } from "@opencode-ai/plugin";

const WATCHED = new Set([
  "session.status",
  "session.idle",
  "session.error",
  "permission.asked",
  "permission.updated",
  "permission.replied",
]);

export const HexmossPlugin: Plugin = async ({ $, directory }) => ({
  event: async ({ event }) => {
    if (!WATCHED.has(event.type)) return;
    const props = (event.properties ?? {}) as Record<string, unknown>;
    const rawStatus = props.status;
    const status =
      typeof rawStatus === "string"
        ? rawStatus
        : rawStatus && typeof rawStatus === "object" && typeof (rawStatus as Record<string, unknown>).type === "string"
          ? { type: (rawStatus as Record<string, unknown>).type }
          : undefined;
    const rawPerm = props.permission;
    const permission =
      typeof rawPerm === "string"
        ? rawPerm
        : rawPerm && typeof rawPerm === "object"
          ? {
              type: typeof (rawPerm as Record<string, unknown>).type === "string" ? (rawPerm as Record<string, unknown>).type : undefined,
              tool: typeof (rawPerm as Record<string, unknown>).tool === "string" ? (rawPerm as Record<string, unknown>).tool : undefined,
              name: typeof (rawPerm as Record<string, unknown>).name === "string" ? (rawPerm as Record<string, unknown>).name : undefined,
            }
          : undefined;
    const minimal = JSON.stringify({
      type: event.type,
      properties: {
        sessionID: typeof props.sessionID === "string" ? props.sessionID : undefined,
        status,
        tool: typeof props.tool === "string" ? props.tool : undefined,
        permission,
        directory:
          typeof props.directory === "string"
            ? props.directory
            : typeof props.cwd === "string"
              ? props.cwd
              : directory,
      },
    });
    await $`+"`printf '%%s' ${minimal} | hexmoss emit --from opencode --quiet`"+`.nothrow().quiet();
  },
});

# Launch the companion pane:
hexmoss watch --species astra
# State file: %s
`, statePath), nil

	default:
		return "", fmt.Errorf("no init snippet for source %q (supported: agy, claude, gemini, codex, opencode)", source)
	}
}
