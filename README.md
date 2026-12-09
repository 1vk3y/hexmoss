# nyxo · 霓索

**Nyxo (霓索)** is an AI-era cyberpunk digital creature atlas & split-free terminal companion for **Antigravity CLI (`agy`)**, **Claude Code**, **Gemini CLI**, **Codex CLI**, and **OpenCode**.

Every turn, tool call, parallel subagent swarm, approval review, and error recovery feeds your active creature—leveling it up, unlocking bilingual **图鉴 / Atlas** evolution stages, and earning developer achievements—while rendering natively inside your terminal's right margin via a lightweight macOS Swift + AppKit transparent overlay (`Nyxo.app`) with **zero split panes** and **zero `statusLine` edits**.

## Highlights

- **Single-Word CLI (`nyxo`)**: Clean commands (`config`, `stats`, `atlas`, `lock`, `emit`, `init`, `preview`, `list`, `watch`, `tmux`).
- **Unified Behavior Switches (`~/.config/nyxo/config.json`)**: All visibility, layering, text-dodge, click-through, scale, and speed options are toggleable via `nyxo config set <key> <value>` or the `Nyxo.app` menu bar with instant 2-way hot-sync.
- **Zero Hardcoded Creatures**: All species and multi-stage evolution lines live in declarative, sandbox-validated JSON packs (`pkg/sprite/packs/*.json`, `~/.config/nyxo/packs/*.json`, `~/.cache/nyxo/packs/*.json`).
- **Bilingual Elements & Atlas (中英文对照)**:
  - `#001–#003` **`astra`** (`星 / Cosmic`): 星芽 Sprout → 星电 Volt (Lv.10) → 星龙 Astra (Lv.25)
  - `#004–#006` **`pyro`** (`火 / Flame`): 火苗 Ember → 焰灵 Pyro (Lv.10) → 炎凤 Solar (Lv.25)
- **Split-Free macOS Overlay (`Nyxo.app`)**:
  - Anchors directly inside the active AI CLI terminal window/pane (supports iTerm2 tabs & `Cmd+D` / `Cmd+Shift+D` splits).
  - Respects native macOS z-order (`occlusion_sync = true`) and automatically dodges or ghost-fades over terminal text (`avoid_text = true`).

## Quick Start

```bash
# Build & install the nyxo CLI
go build -o ~/.local/bin/nyxo ./cmd/nyxo

# Inspect config switches, growth profile, and bilingual Atlas
nyxo config list
nyxo stats
nyxo atlas
nyxo preview astra --stage 2

# Toggle behavior switches (hot-synced with Nyxo.app)
nyxo config set placement attached
nyxo config set terminal_only true
nyxo config set occlusion_sync true
nyxo config set avoid_text true
nyxo config set click_through false

# Generate integration snippets for your AI CLI
nyxo init agy
nyxo init claude
nyxo init codex
nyxo init opencode

# Build & install the native macOS overlay
./macos/build.sh
./macos/install.sh --autostart
```

## License

Licensed under the [Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE) for upstream attribution.
