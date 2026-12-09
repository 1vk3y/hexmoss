#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
APP_DIR="$SCRIPT_DIR/build/Nyxo.app"
MACOS_DIR="$APP_DIR/Contents/MacOS"
RES_DIR="$APP_DIR/Contents/Resources"

mkdir -p "$MACOS_DIR" "$RES_DIR"

echo "1/3 Exporting bundled JSON species packs from Go core..."
(cd "$REPO_ROOT" && go run ./cmd/nyxo list --json > "$RES_DIR/themes.json")

echo "2/3 Compiling native Swift + AppKit Nyxo.app..."
swiftc -O \
  -parse-as-library \
  -framework AppKit \
  -framework Foundation \
  -framework CoreGraphics \
  -framework Carbon \
  "$SCRIPT_DIR/Sources/Models.swift" \
  "$SCRIPT_DIR/Sources/ConfigStore.swift" \
  "$SCRIPT_DIR/Sources/HotKeyManager.swift" \
  "$SCRIPT_DIR/Sources/StateWatcher.swift" \
  "$SCRIPT_DIR/Sources/TextTerrainEngine.swift" \
  "$SCRIPT_DIR/Sources/WindowTracker.swift" \
  "$SCRIPT_DIR/Sources/PixelCanvasView.swift" \
  "$SCRIPT_DIR/Sources/OverlayWindow.swift" \
  "$SCRIPT_DIR/Sources/main.swift" \
  -o "$MACOS_DIR/Nyxo"

cp "$SCRIPT_DIR/Info.plist" "$APP_DIR/Contents/Info.plist"

echo "3/3 Ad-hoc signing local bundle..."
if command -v codesign >/dev/null 2>&1; then
  codesign --force --deep --sign - "$APP_DIR" >/dev/null 2>&1 || true
fi

echo "Built: $APP_DIR"
ls -lh "$MACOS_DIR/Nyxo" "$RES_DIR/themes.json"
