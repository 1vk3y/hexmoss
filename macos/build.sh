#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
APP_DIR="$SCRIPT_DIR/build/Hexmoss.app"
MACOS_DIR="$APP_DIR/Contents/MacOS"
RES_DIR="$APP_DIR/Contents/Resources"
RES_BIN_DIR="$RES_DIR/bin"

mkdir -p "$MACOS_DIR" "$RES_DIR" "$RES_BIN_DIR"

HOST_ARCH="$(uname -m)"
if [ "$HOST_ARCH" = "arm64" ]; then
  NATIVE_GOARCH="arm64"
else
  NATIVE_GOARCH="amd64"
fi

VERSION="${VERSION:-v0.8.1}"
CLEAN_VER="${VERSION#v}"
if [ -n "${BUILD_NUMBER:-}" ]; then
  BUNDLE_BUILD_NUM="$BUILD_NUMBER"
elif [[ "$CLEAN_VER" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
  BUNDLE_BUILD_NUM="$((10#${BASH_REMATCH[1]} * 10000 + 10#${BASH_REMATCH[2]} * 100 + 10#${BASH_REMATCH[3]}))"
else
  BUNDLE_BUILD_NUM="801"
fi

echo "1/4 Building bundled Go CLI & exporting bundled JSON species packs..."
CLI_STAGE_BIN="$SCRIPT_DIR/build/hexmoss-cli"
(cd "$REPO_ROOT" && GOOS=darwin GOARCH="$NATIVE_GOARCH" CGO_ENABLED=1 CC="/usr/bin/clang -mmacosx-version-min=13.0" go build -ldflags "-X main.Version=${VERSION}" -o "$CLI_STAGE_BIN" ./cmd/hexmoss)
# Run the staged CLI outside Hexmoss.app to export themes.json before copying into the
# bundle, avoiding macOS first-run bundle write locks (EIO) when executing from *.app.
"$CLI_STAGE_BIN" list --builtin-only --json > "$RES_DIR/themes.json"
cp -p "$CLI_STAGE_BIN" "$RES_BIN_DIR/hexmoss"
rm -f "$CLI_STAGE_BIN"

echo "2/4 Compiling native Swift + AppKit Hexmoss.app..."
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
  "$SCRIPT_DIR/Sources/PixelCeremonyPanel.swift" \
  "$SCRIPT_DIR/Sources/ForgeWorkshopWindow.swift" \
  "$SCRIPT_DIR/Sources/OverlayWindow.swift" \
  "$SCRIPT_DIR/Sources/main.swift" \
  -o "$MACOS_DIR/Hexmoss"

echo "3/4 Installing Info.plist, AppIcon & Licenses..."
cp "$SCRIPT_DIR/Info.plist" "$APP_DIR/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${CLEAN_VER}" "$APP_DIR/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion ${BUNDLE_BUILD_NUM}" "$APP_DIR/Contents/Info.plist"
if [ -f "$SCRIPT_DIR/Resources/AppIcon.icns" ]; then
  cp "$SCRIPT_DIR/Resources/AppIcon.icns" "$RES_DIR/AppIcon.icns"
fi
mkdir -p "$RES_DIR/Licenses"
for f in LICENSE ASSETS_LICENSE.md NOTICE THIRD_PARTY_NOTICES.md; do
  if [ -f "$REPO_ROOT/$f" ]; then
    cp "$REPO_ROOT/$f" "$RES_DIR/Licenses/$f"
  fi
done

echo "4/4 Ad-hoc signing local bundle..."
if command -v codesign >/dev/null 2>&1; then
  codesign --force --sign - "$RES_BIN_DIR/hexmoss" >/dev/null 2>&1 || true
  codesign --force --deep --sign - "$APP_DIR" >/dev/null 2>&1 || true
fi

echo "Built: $APP_DIR"
ls -lh "$MACOS_DIR/Hexmoss" "$RES_BIN_DIR/hexmoss" "$RES_DIR/themes.json"
