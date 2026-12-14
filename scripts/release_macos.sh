#!/usr/bin/env bash
set -euo pipefail

# Build Universal2 (arm64 + x86_64) macOS release artifacts for Hexmoss:
#   1. dist/hexmoss_<version>_darwin_universal.tar.gz   (Homebrew Formula CLI — signed & notarized)
#   2. dist/Hexmoss-<version>-universal.dmg             (Homebrew Cask & Direct DMG — signed & notarized)
#   3. dist/SHA256SUMS.txt
#
# Local unsigned dry-run:
#   ./scripts/release_macos.sh --version v0.8.2 --skip-sign --skip-notarize
#
# Full Developer ID signed & Apple notarized build:
#   DEVELOPER_ID="Developer ID Application: Your Name (TEAMID)" \
#   NOTARY_PROFILE="hexmoss-notary" \
#   ./scripts/release_macos.sh --version v0.8.2

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DIST_DIR="$REPO_ROOT/dist"

VERSION="${VERSION:-v0.8.2}"
SKIP_SIGN=0
SKIP_NOTARIZE=0
REQUIRE_CLEAN_VCS="${REQUIRE_CLEAN_VCS:-0}"
DEVELOPER_ID="${DEVELOPER_ID:-}"
NOTARY_PROFILE="${NOTARY_PROFILE:-}"

while [ $# -gt 0 ]; do
  case "$1" in
    --version)
      if [ $# -lt 2 ]; then
        echo "ERROR: --version requires a value" >&2
        exit 2
      fi
      VERSION="$2"
      shift 2
      ;;
    --skip-sign) SKIP_SIGN=1; shift ;;
    --skip-notarize) SKIP_NOTARIZE=1; shift ;;
    --require-clean-vcs) REQUIRE_CLEAN_VCS=1; shift ;;
    -h|--help)
      sed -n '3,16p' "$0"
      exit 0
      ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

if [[ ! "$VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*)|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)(\.((0|[1-9][0-9]*)|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*))*)?$ ]]; then
  echo "ERROR: invalid version tag format: $VERSION (expected strict SemVer 2.0.0 vX.Y.Z without leading zeros)" >&2
  exit 2
fi

CLEAN_VER="${VERSION#v}"
STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/hexmoss-release.XXXXXX")"
trap 'rm -rf "$STAGE_DIR"' EXIT

mkdir -p "$DIST_DIR"

submit_notary() {
  local target="$1"
  if [ -n "$NOTARY_PROFILE" ]; then
    xcrun notarytool submit "$target" --keychain-profile "$NOTARY_PROFILE" --wait
  elif [ -n "${APPLE_NOTARY_KEY_PATH:-}" ] && [ -n "${APPLE_NOTARY_KEY_ID:-}" ] && [ -n "${APPLE_NOTARY_ISSUER:-}" ]; then
    xcrun notarytool submit "$target" \
      --key "$APPLE_NOTARY_KEY_PATH" \
      --key-id "$APPLE_NOTARY_KEY_ID" \
      --issuer "$APPLE_NOTARY_ISSUER" \
      --wait
  else
    echo "ERROR: Set NOTARY_PROFILE or APPLE_NOTARY_KEY_PATH/KEY_ID/ISSUER (or pass --skip-notarize)." >&2
    exit 1
  fi
}

echo "==> [1/6] Building Universal2 Go CLI (arm64 + amd64, Security.framework Keychain) for ${VERSION}..."
(
  cd "$REPO_ROOT"
  go version
  GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 CC="/usr/bin/clang -arch arm64 -mmacosx-version-min=13.0" go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o "$STAGE_DIR/hexmoss-arm64" ./cmd/hexmoss
  GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 CC="/usr/bin/clang -arch x86_64 -mmacosx-version-min=13.0" go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o "$STAGE_DIR/hexmoss-amd64" ./cmd/hexmoss
)
lipo -create -output "$STAGE_DIR/hexmoss" "$STAGE_DIR/hexmoss-arm64" "$STAGE_DIR/hexmoss-amd64"
chmod +x "$STAGE_DIR/hexmoss"
lipo -info "$STAGE_DIR/hexmoss"

if [ "$REQUIRE_CLEAN_VCS" -eq 1 ]; then
  EXPECTED_SHA="$(git -C "$REPO_ROOT" rev-parse HEAD)"
  BUILD_INFO="$(go version -m "$STAGE_DIR/hexmoss-arm64")"
  if ! printf '%s\n' "$BUILD_INFO" | grep -q "vcs.revision=${EXPECTED_SHA}"; then
    echo "ERROR: built CLI revision does not match HEAD (${EXPECTED_SHA})" >&2
    printf '%s\n' "$BUILD_INFO" >&2
    exit 1
  fi
  if printf '%s\n' "$BUILD_INFO" | grep -q "vcs.modified=true"; then
    echo "ERROR: built CLI reports vcs.modified=true on formal release build" >&2
    exit 1
  fi
  echo "  Verified clean VCS revision ${EXPECTED_SHA} in built binary."
fi

echo "==> [2/6] Signing Universal2 Go CLI (single signed binary shared by App & tarball)..."
if [ "$SKIP_SIGN" -eq 0 ]; then
  if [ -z "$DEVELOPER_ID" ]; then
    echo "ERROR: DEVELOPER_ID is required when signing is enabled (or pass --skip-sign)." >&2
    exit 1
  fi
  codesign --force --options runtime --timestamp --sign "$DEVELOPER_ID" "$STAGE_DIR/hexmoss"
  codesign --verify --strict --verbose=2 "$STAGE_DIR/hexmoss"
  for arch in arm64 x86_64; do
    CS_INFO="$(codesign -dvv --arch="$arch" "$STAGE_DIR/hexmoss" 2>&1)"
    if [[ "$CS_INFO" != *"Authority=Developer ID Application"* ]] || [[ "$CS_INFO" != *"(runtime)"* ]]; then
      echo "ERROR: CLI slice $arch missing Developer ID Application Hardened Runtime signature" >&2
      printf '%s\n' "$CS_INFO" >&2
      exit 1
    fi
  done
else
  echo "  (--skip-sign set: applying local ad-hoc signature to CLI)"
  codesign --force --sign - "$STAGE_DIR/hexmoss" >/dev/null 2>&1 || true
fi

echo "==> [3/6] Building Universal2 Swift Hexmoss.app (arm64 + x86_64)..."
APP_DIR="$STAGE_DIR/Hexmoss.app"
MACOS_DIR="$APP_DIR/Contents/MacOS"
RES_DIR="$APP_DIR/Contents/Resources"
RES_BIN_DIR="$RES_DIR/bin"
RES_LIC_DIR="$RES_DIR/Licenses"
mkdir -p "$MACOS_DIR" "$RES_DIR" "$RES_BIN_DIR" "$RES_LIC_DIR"

cp -p "$STAGE_DIR/hexmoss" "$RES_BIN_DIR/hexmoss"
"$STAGE_DIR/hexmoss" list --builtin-only --json > "$RES_DIR/themes.json"
cp "$REPO_ROOT/LICENSE" "$REPO_ROOT/ASSETS_LICENSE.md" "$REPO_ROOT/NOTICE" "$REPO_ROOT/THIRD_PARTY_NOTICES.md" "$RES_LIC_DIR/"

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
  -o "$STAGE_DIR/Hexmoss-arm64"

swiftc -O -parse-as-library \
  -target x86_64-apple-macosx13.0 \
  -framework AppKit -framework Foundation -framework CoreGraphics -framework Carbon \
  "${SWIFT_SOURCES[@]}" \
  -o "$STAGE_DIR/Hexmoss-x86_64"

lipo -create -output "$MACOS_DIR/Hexmoss" "$STAGE_DIR/Hexmoss-arm64" "$STAGE_DIR/Hexmoss-x86_64"
chmod +x "$MACOS_DIR/Hexmoss"
lipo -info "$MACOS_DIR/Hexmoss"

if [ -n "${BUILD_NUMBER:-}" ]; then
  BUNDLE_BUILD_NUM="$BUILD_NUMBER"
elif [[ "$CLEAN_VER" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
  BUNDLE_BUILD_NUM="$((10#${BASH_REMATCH[1]} * 10000 + 10#${BASH_REMATCH[2]} * 100 + 10#${BASH_REMATCH[3]}))"
else
  BUNDLE_BUILD_NUM="802"
fi

cp "$REPO_ROOT/macos/Info.plist" "$APP_DIR/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${CLEAN_VER}" "$APP_DIR/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion ${BUNDLE_BUILD_NUM}" "$APP_DIR/Contents/Info.plist"
if [ -f "$REPO_ROOT/macos/Resources/AppIcon.icns" ]; then
  cp "$REPO_ROOT/macos/Resources/AppIcon.icns" "$RES_DIR/AppIcon.icns"
fi

echo "==> [4/6] Code signing Hexmoss.app & packaging Universal2 CLI tarball..."
if [ "$SKIP_SIGN" -eq 0 ]; then
  codesign --force --options runtime --timestamp \
    --entitlements "$REPO_ROOT/macos/Hexmoss.entitlements" \
    --sign "$DEVELOPER_ID" "$APP_DIR"
  codesign --verify --deep --strict --verbose=2 "$APP_DIR"
  if [ "$SKIP_NOTARIZE" -eq 0 ]; then
    # Notarize & staple Hexmoss.app directly BEFORE packaging into the DMG so
    # extracted copies of Hexmoss.app carry their own validated offline ticket.
    APP_NOTARY_ZIP="$STAGE_DIR/Hexmoss-${CLEAN_VER}-app.zip"
    ditto -c -k --keepParent "$APP_DIR" "$APP_NOTARY_ZIP"
    echo "  Submitting Hexmoss.app zip to Apple notarization (for standalone offline staple)..."
    submit_notary "$APP_NOTARY_ZIP"
    xcrun stapler staple "$APP_DIR"
    xcrun stapler validate "$APP_DIR"
  fi
else
  echo "  (--skip-sign set: applying local ad-hoc signature to Hexmoss.app)"
  codesign --force --deep --sign - "$APP_DIR" >/dev/null 2>&1 || true
fi

CLI_TAR="$DIST_DIR/hexmoss_${CLEAN_VER}_darwin_universal.tar.gz"
CLI_STAGE="$STAGE_DIR/cli-pkg"
mkdir -p "$CLI_STAGE"
cp -p "$STAGE_DIR/hexmoss" "$CLI_STAGE/hexmoss"
cp "$REPO_ROOT/LICENSE" "$REPO_ROOT/ASSETS_LICENSE.md" "$REPO_ROOT/NOTICE" "$REPO_ROOT/THIRD_PARTY_NOTICES.md" "$REPO_ROOT/README.md" "$CLI_STAGE/"
tar -C "$CLI_STAGE" -czf "$CLI_TAR" .

# Verify extracted standalone tarball CLI matches expected architectures & signature
CLI_VERIFY_DIR="$STAGE_DIR/cli-verify"
mkdir -p "$CLI_VERIFY_DIR"
tar -xzf "$CLI_TAR" -C "$CLI_VERIFY_DIR"
lipo -info "$CLI_VERIFY_DIR/hexmoss"
if [ "$SKIP_SIGN" -eq 0 ]; then
  codesign --verify --strict --verbose=2 "$CLI_VERIFY_DIR/hexmoss"
  for arch in arm64 x86_64; do
    CS_INFO="$(codesign -dvv --arch="$arch" "$CLI_VERIFY_DIR/hexmoss" 2>&1)"
    if [[ "$CS_INFO" != *"Authority=Developer ID Application"* ]] || [[ "$CS_INFO" != *"(runtime)"* ]]; then
      echo "ERROR: extracted tarball CLI slice $arch missing Developer ID Hardened Runtime signature" >&2
      printf '%s\n' "$CS_INFO" >&2
      exit 1
    fi
  done
fi

echo "==> [5/6] Packaging Universal2 macOS DMG..."
DMG_PATH="$DIST_DIR/Hexmoss-${CLEAN_VER}-universal.dmg"
DMG_STAGE="$STAGE_DIR/dmg-root"
mkdir -p "$DMG_STAGE"
cp -R "$APP_DIR" "$DMG_STAGE/Hexmoss.app"
ln -s /Applications "$DMG_STAGE/Applications"
rm -f "$DMG_PATH"
hdiutil create -volname "Hexmoss ${VERSION}" \
  -srcfolder "$DMG_STAGE" \
  -ov -format UDZO \
  "$DMG_PATH" >/dev/null

if [ "$SKIP_SIGN" -eq 0 ]; then
  codesign --force --timestamp --sign "$DEVELOPER_ID" "$DMG_PATH"
fi

echo "==> [6/6] Apple Notarization & Checksums..."
if [ "$SKIP_NOTARIZE" -eq 0 ] && [ "$SKIP_SIGN" -eq 0 ]; then
  # 1. Notarize standalone CLI archive explicitly so direct CLI tarball installs are covered in Apple's notary DB
  CLI_NOTARY_ZIP="$STAGE_DIR/hexmoss_${CLEAN_VER}_darwin_universal.zip"
  ditto -c -k "$CLI_STAGE/hexmoss" "$CLI_NOTARY_ZIP"
  echo "  Submitting standalone CLI zip to Apple notarization..."
  submit_notary "$CLI_NOTARY_ZIP"

  # 2. Notarize DMG, staple offline ticket, and validate with Gatekeeper spctl
  echo "  Submitting Universal2 DMG to Apple notarization..."
  submit_notary "$DMG_PATH"
  xcrun stapler staple "$DMG_PATH"
  xcrun stapler validate "$DMG_PATH"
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
