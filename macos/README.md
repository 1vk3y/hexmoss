# Hexmoss macOS Native Overlay (`Hexmoss.app`)

A tiny (`~480 KB`), pure **Swift + AppKit** transparent companion that anchors directly inside the blank right-hand margin of your active AI CLI terminal window—no split panes, no `statusLine` clutter, no Electron bloat, and no Dock icon (`LSUIElement`).

## Highlights

- **Unified 2-Way Config Center (`~/.config/hexmoss/config.json`)**: Every toggle (`placement`, `terminal_only`, `occlusion_sync`, `iterm_automation`, `avoid_text`, `text_interaction`, `click_through`, `pop_out_urgent`, `show_pill_on_hover`, `scale`, `speed`, `active_species`) hot-syncs instantaneously between `hexmoss config set ...` and the `Hexmoss.app` menu bar.
- **Split-Free Window & Pane Anchoring (Zero Permissions by Default)**: Tracks terminal geometry via `CGWindowListCopyWindowInfo` (adaptive 60fps while moving/resizing, ~0% CPU while idle) and layers cleanly at `.normal` level via `order(.above, relativeTo:)` when `occlusion_sync = true` so other apps cover the creature naturally—requiring **zero** macOS Automation, Accessibility, or Screen Recording permissions out of the box.
- **Opt-In iTerm2 Enhanced Bridge (`iterm_automation = false` by default)**: When explicitly enabled in the menu bar or via `hexmoss config set iterm_automation true`, uses gated iTerm2 AppleEvents (active foreground iTerm2 sessions only—completely silent when idle or in the background) to match active tab/pane session UUIDs and TTYs for split-pane anchoring and in-memory visible line-width terrain/text dodging.
- **Data-Driven Atlas, Growth & Achievements**: Loads species & multi-stage evolution packs dynamically from bundled `themes.json` (exported from `pkg/sprite/packs/*.json`) plus `~/.config/hexmoss/packs/` & `~/.cache/hexmoss/packs/`, tracks `~/.cache/hexmoss/profile.json`, plays white-silhouette evolution flashes, supports **定形锁 / Lock**, and shows non-intrusive achievement toasts.

## Build & Install (Source Build — No Apple Notarization Needed)

Requires macOS 13+, Go 1.24+, and Xcode Command Line Tools (`swiftc`):

```bash
# Build local bundle to macos/build/Hexmoss.app
./macos/build.sh

# Install to /Applications/Hexmoss.app (add --autostart for silent login startup)
./macos/install.sh --autostart

# Uninstall application & LaunchAgent (preserves ~/.cache/hexmoss/profile.json & ~/.config/hexmoss/config.json)
./macos/uninstall.sh
```
