# nyxo · 霓索

**Nyxo (霓索)** is an AI-era cyberpunk digital creature atlas & split-free terminal companion for **Antigravity CLI (`agy`)**, **Claude Code**, **Gemini CLI**, **Codex CLI**, and **OpenCode**.

Every turn, tool call, parallel subagent swarm, approval review, and error recovery feeds your active creature—leveling it up, unlocking bilingual **图鉴 / Atlas** evolution stages, and earning developer achievements—while rendering natively inside your terminal's right margin via a lightweight macOS Swift + AppKit transparent overlay (`Nyxo.app`) with **zero split panes** and **zero `statusLine` edits**.

## Highlights

- **Single-Word CLI (`nyxo`)**: Clean commands (`start`, `hatch`, `config`, `stats`, `atlas`, `lock`, `emit`, `init`, `preview`, `list`, `watch`, `tmux`).
- **Interactive Starter Trio & 3 Mystery Eggs (`nyxo start` / `nyxo hatch`)**:
  - Data-driven starters (`"starter": true` in JSON, zero hardcoded IDs):
    - `#001–#003` **`astra`** (`星 / Cosmic`): 星芽 Sprout → 星电 Volt (Lv.10) → 星龙 Astra (Lv.25)
    - `#004–#006` **`pyro`** (`火 / Flame`): 火苗 Ember → 焰灵 Pyro (Lv.10) → 炎凤 Solar (Lv.25)
    - `#007–#009` **`sylva`** (`草 / Grass`): 芽宝 Moss → 藤狐 Fern (Lv.10) → 森鹿 Sylva (Lv.25)
  - 3 Candidate Mystery Eggs (`脉冲蛋 Pulse Egg`, `余烬蛋 Ember Egg`, `幽影蛋 Shadow Egg`) with anti-cheese dual-factor incubation (real companion time + AI coding heat) and 3-stage shell progression.
- **5-Dimensional AI Feeding Nutrients & Rich Postures**: Feeds `算力 / Compute`, `工具 / Craft`, `协作 / Swarm`, `韧性 / Grit`, and `夜行 / Night` from real CLI turns, tools, context usage, subagents, approvals, recoveries, and late-night sessions; supports `idle`, `thinking`, `working`, `subagents_running`, `waiting_approval`, `error`, `sleeping` (`Zzz`), and `hatching`.
- **Unified Behavior Switches (`~/.config/nyxo/config.json`)**: Interactive TUI (`nyxo config`) & `Nyxo.app` menu bar (`简体中文` / `English` switchable) with instant 2-way hot-sync, `⌃⌥N` global menu hotkey, and hold-`⌥` grab.
- **Zero Hardcoded Creatures**: All species, eggs, and multi-stage evolution lines live in declarative, sandbox-validated JSON packs (`pkg/sprite/packs/*.json`, `~/.config/nyxo/packs/*.json`, `~/.cache/nyxo/packs/*.json`).
- **Split-Free macOS Overlay (`Nyxo.app`)**:
  - Anchors directly inside the active AI CLI terminal window/pane (supports iTerm2 tabs & `Cmd+D` / `Cmd+Shift+D` splits) and respects native macOS z-order (`occlusion_sync = true`).
  - **Text-as-Terrain & 5 Habitat Locomotion Modes (`text_interaction = terrain | dodge | off`, zero Screen Recording permission)**:
    - **`walker` (陆行)**: Walks, runs, and jumps on top of long terminal text lines; clings/hangs off right cliff edges and drops to lower lines.
    - **`flier` (飞行)**: Glides gracefully through clear terminal pockets and occasionally perches briefly on text tops.
    - **`swimmer` (游弋)**: Treats the terminal window as an ocean/river, swimming smoothly around text reefs with rising pixel bubbles.
    - **`phaser` (跃迁)**: Blinks across dense output with cyber-glitch scanlines and enters stealth phase cloak when surrounded.
    - **`rooted` (扎根)**: Anchors along the terminal window edge, spreading pixel roots and blooming fuller as level and coding activity grow.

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
