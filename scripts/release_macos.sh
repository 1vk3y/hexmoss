#!/usr/bin/env bash
set -euo pipefail

# Build Universal2 (arm64 + x86_64) macOS release artifacts for Nyxo:
#   1. dist/nyxo_<version>_darwin_universal.tar.gz   (Homebrew Formula CLI)
#   2. dist/Nyxo-<version>-universal.dmg             (Homebrew Cask & Direct DMG)
#   3. dist/SHA256SUMS.txt
#
# Local unsigned dry-run:
#   ./scripts/release_macos.sh --version v0.8.0 --skip-sign --skip-notarize
#
# Full Developer ID signed & Apple notarized build:
#   DEVELOPER_ID="Developer ID Application: Your Name (TEAMID)" \
#   NOTARY_PROFILE="nyxo-notary" \
#   ./scripts/release_macos.sh --version v1.0.0

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DIST_DIR="$REPO_ROOT/dist"

VERSION="${VERSION:-v0.8.0}"
SKIP_SIGN=0
SKIP_NOTARIZE=0
DEVELOPER_ID="${DEVELOPER_ID:-}"
NOTARY_PROFILE="${NOTARY_PROFILE:-}"

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --skip-sign) SKIP_SIGN=1; shift ;;
    --skip-notarize) SKIP_NOTARIZE=1; shift ;;
    -h|--help)
      sed -n '3,16p' "$0"
      exit 0
      ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

CLEAN_VER="${VERSION#v}"
STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/nyxo-release.XXXXXX")"
trap 'rm -rf "$STAGE_DIR"' EXIT

mkdir -p "$DIST_DIR"

echo "==> [1/6] Building Universal2 Go CLI (arm64 + amd64) for ${VERSION}..."
(
  cd "$REPO_ROOT"
  GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o "$STAGE_DIR/nyxo-arm64" ./cmd/nyxo
  GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o "$STAGE_DIR/nyxo-amd64" ./cmd/nyxo
)
lipo -create -output "$STAGE_DIR/nyxo" "$STAGE_DIR/nyxo-arm64" "$STAGE_DIR/nyxo-amd64"
chmod +x "$STAGE_DIR/nyxo"
lipo -info "$STAGE_DIR/nyxo"

echo "==> [2/6] Building Universal2 Swift Nyxo.app (arm64 + x86_64)..."
APP_DIR="$STAGE_DIR/Nyxo.app"
MACOS_DIR="$APP_DIR/Contents/MacOS"
RES_DIR="$APP_DIR/Contents/Resources"
RES_BIN_DIR="$RES_DIR/bin"
mkdir -p "$MACOS_DIR" "$RES_DIR" "$RES_BIN_DIR"

cp "$STAGE_DIR/nyxo" "$RES_BIN_DIR/nyxo"
"$STAGE_DIR/nyxo" list --builtin-only --json > "$RES_DIR/themes.json"

SWIFT_SOURCES=(
  "$REPO_ROOT/macos/Sources/Models.swift"
  "$REPO_ROOT/macos/Sources/ConfigStore.swift"
  "$REPO_ROOT/macos/Sources/HotKeyManager.swift"
  "$REPO_ROOT/macos/Sources/StateWatcher.swift"
  "$REPO_ROOT/macos/Sources/TextTerrainEngine.swift"
  "$REPO_ROOT/macos/Sources/WindowTracker.swift"
  "$REPO_ROOT/macos/Sources/PixelCanvasView.swift"
  "$REPO_ROOT/macos/Sources/PixelCeremonyPanel.swift"
  "$REPO_ROOT/macos/Sources/ForgeWorkshopWindow.swift"
  "$REPO_ROOT/macos/Sources/OverlayWindow.swift"
  "$REPO_ROOT/macos/Sources/main.swift"
)

swiftc -O -parse-as-library \
  -target arm64-apple-macosx13.0 \
  -framework AppKit -framework Foundation -framework CoreGraphics -framework Carbon \
  "${SWIFT_SOURCES[@]}" \
  -o "$STAGE_DIR/Nyxo-arm64"

swiftc -O -parse-as-library \
  -target x86_64-apple-macosx13.0 \
  -framework AppKit -framework Foundation -framework CoreGraphics -framework Carbon \
  "${SWIFT_SOURCES[@]}" \
  -o "$STAGE_DIR/Nyxo-x86_64"

lipo -create -output "$MACOS_DIR/Nyxo" "$STAGE_DIR/Nyxo-arm64" "$STAGE_DIR/Nyxo-x86_64"
chmod +x "$MACOS_DIR/Nyxo"
lipo -info "$MACOS_DIR/Nyxo"

cp "$REPO_ROOT/macos/Info.plist" "$APP_DIR/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${CLEAN_VER}" "$APP_DIR/Contents/Info.plist"
if [ -f "$REPO_ROOT/macos/Resources/AppIcon.icns" ]; then
  cp "$REPO_ROOT/macos/Resources/AppIcon.icns" "$RES_DIR/AppIcon.icns"
fi

echo "==> [3/6] Code signing Nyxo.app & bundled CLI..."
if [ "$SKIP_SIGN" -eq 0 ]; then
  if [ -z "$DEVELOPER_ID" ]; then
    echo "ERROR: DEVELOPER_ID is required when signing is enabled (or pass --skip-sign)." >&2
    exit 1
  fi
  codesign --force --options runtime --timestamp --sign "$DEVELOPER_ID" "$RES_BIN_DIR/nyxo"
  codesign --force --options runtime --timestamp \
    --entitlements "$REPO_ROOT/macos/Nyxo.entitlements" \
    --sign "$DEVELOPER_ID" "$APP_DIR"
  codesign --verify --deep --strict --verbose=2 "$APP_DIR"
else
  echo "  (--skip-sign set: applying local ad-hoc signature)"
  codesign --force --sign - "$RES_BIN_DIR/nyxo" >/dev/null 2>&1 || true
  codesign --force --deep --sign - "$APP_DIR" >/dev/null 2>&1 || true
fi

echo "==> [4/6] Packaging Universal2 CLI tarball..."
CLI_TAR="$DIST_DIR/nyxo_${CLEAN_VER}_darwin_universal.tar.gz"
CLI_STAGE="$STAGE_DIR/cli-pkg"
mkdir -p "$CLI_STAGE"
cp "$STAGE_DIR/nyxo" "$CLI_STAGE/nyxo"
cp "$REPO_ROOT/LICENSE" "$REPO_ROOT/ASSETS_LICENSE.md" "$REPO_ROOT/NOTICE" "$REPO_ROOT/README.md" "$CLI_STAGE/"
tar -C "$CLI_STAGE" -czf "$CLI_TAR" .

echo "==> [5/6] Packaging Universal2 macOS DMG..."
DMG_PATH="$DIST_DIR/Nyxo-${CLEAN_VER}-universal.dmg"
DMG_STAGE="$STAGE_DIR/dmg-root"
mkdir -p "$DMG_STAGE"
cp -R "$APP_DIR" "$DMG_STAGE/Nyxo.app"
ln -s /Applications "$DMG_STAGE/Applications"
rm -f "$DMG_PATH"
hdiutil create -volname "Nyxo ${VERSION}" \
  -srcfolder "$DMG_STAGE" \
  -ov -format UDZO \
  "$DMG_PATH" >/dev/null

if [ "$SKIP_SIGN" -eq 0 ]; then
  codesign --force --timestamp --sign "$DEVELOPER_ID" "$DMG_PATH"
fi

echo "==> [6/6] Apple Notarization & Checksums..."
if [ "$SKIP_NOTARIZE" -eq 0 ] && [ "$SKIP_SIGN" -eq 0 ]; then
  if [ -n "$NOTARY_PROFILE" ]; then
    xcrun notarytool submit "$DMG_PATH" --keychain-profile "$NOTARY_PROFILE" --wait
  elif [ -n "${APPLE_NOTARY_KEY_PATH:-}" ] && [ -n "${APPLE_NOTARY_KEY_ID:-}" ] && [ -n "${APPLE_NOTARY_ISSUER:-}" ]; then
    xcrun notarytool submit "$DMG_PATH" \
      --key "$APPLE_NOTARY_KEY_PATH" \
      --key-id "$APPLE_NOTARY_KEY_ID" \
      --issuer "$APPLE_NOTARY_ISSUER" \
      --wait
  else
    echo "ERROR: Set NOTARY_PROFILE or APPLE_NOTARY_KEY_PATH/KEY_ID/ISSUER (or pass --skip-notarize)." >&2
    exit 1
  fi
  xcrun stapler staple "$DMG_PATH"
  spctl --assess --type open --context context:primary-signature -vv "$DMG_PATH"
else
  echo "  (--skip-notarize / --skip-sign active: skipped Apple notarization)"
fi

(
  cd "$DIST_DIR"
  shasum -a 256 "$(basename "$CLI_TAR")" "$(basename "$DMG_PATH")" > SHA256SUMS.txt
)
echo "Done! Artifacts ready in $DIST_DIR:"
ls -lh "$CLI_TAR" "$DMG_PATH" "$DIST_DIR/SHA256SUMS.txt"
cat "$DIST_DIR/SHA256SUMS.txt"
