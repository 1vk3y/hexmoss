# Nyxo macOS Native Overlay (`Nyxo.app`)

A tiny (`~480 KB`), pure **Swift + AppKit** transparent companion that anchors directly inside the blank right-hand margin of your active AI CLI terminal window—no split panes, no `statusLine` clutter, no Electron bloat, and no Dock icon (`LSUIElement`).

## Highlights

- **Unified 2-Way Config Center (`~/.config/nyxo/config.json`)**: Every toggle (`placement`, `terminal_only`, `occlusion_sync`, `avoid_text`, `text_interaction`, `click_through`, `pop_out_urgent`, `show_pill_on_hover`, `show_nameplate`, `scale`, `speed`, `active_species`) hot-syncs instantaneously between `nyxo config set ...` and the `Nyxo.app` menu bar.
- **Split-Free Window & Pane Anchoring**: Tracks terminal geometry via `CGWindowListCopyWindowInfo` (adaptive 60fps while moving/resizing, ~0% CPU while idle) and layers cleanly at `.normal` level via `order(.above, relativeTo:)` when `occlusion_sync = true` so other apps cover the creature naturally.
- **iTerm2 Multi-Tab & Split-Pane Precision**: Uses a one-time iTerm2 Automation prompt to match active tab/pane session UUIDs and TTYs against `~/.cache/nyxo/sessions/*.json`—hiding automatically on plain shell tabs (`terminal_only = true`) and tracking concurrent AI CLI tabs independently (with proportional sub-rect anchoring on horizontal `Cmd+D` and vertical `Cmd+Shift+D` splits).
- **Smart Terminal Text Avoidance (iTerm2)**: Low-frequency background check of visible screen line widths (pure in-memory, zero Screen Recording permission):
  - Holds still when the current right-margin slot is blank.
  - Smoothly glides to the nearest blank right-margin slot when long output reaches the creature.
  - Fades to `18%` ghost opacity with temporary click-through when full-width code/diffs fill all slots, so text remains readable and selectable underneath.
- **Data-Driven Atlas, Growth & Achievements**: Loads species & multi-stage evolution packs dynamically from bundled `themes.json` (exported from `pkg/sprite/packs/*.json`) plus `~/.config/nyxo/packs/` & `~/.cache/nyxo/packs/`, tracks `~/.cache/nyxo/profile.json`, plays white-silhouette evolution flashes, supports **定形锁 / Lock**, and shows non-intrusive achievement toasts.

## Build & Install (Source Build — No Apple Notarization Needed)

Requires macOS 13+, Go 1.18+, and Xcode Command Line Tools (`swiftc`):

```bash
# Build local bundle to macos/build/Nyxo.app
./macos/build.sh

# Install to /Applications/Nyxo.app (add --autostart for silent login startup)
./macos/install.sh --autostart

# Uninstall application & LaunchAgent (preserves ~/.cache/nyxo/profile.json & ~/.config/nyxo/config.json)
./macos/uninstall.sh
```
