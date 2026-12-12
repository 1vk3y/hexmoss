#!/usr/bin/env bash
set -euo pipefail

# Independently verifies publicly downloadable GitHub Release artifacts BEFORE
# updating 1vk3y/homebrew-nyxo:
#   1. Downloads CLI tarball, DMG, and SHA256SUMS.txt WITHOUT authentication
#   2. Verifies SHA-256 checksums match both SHA256SUMS.txt and expected hashes
#   3. Verifies both CLI slices (arm64 + x86_64) record EXPECTED_SHA & vcs.modified=false
#   4. Verifies exact EXPECTED_DEVELOPER_ID + Hardened Runtime on CLI & Nyxo.app
#   5. Verifies Apple notarization staple (xcrun stapler validate) & Gatekeeper (spctl)
#   6. Verifies tarball CLI and DMG-embedded CLI are byte-identical

: "${RELEASE_TAG:?RELEASE_TAG is required}"
: "${CLEAN_VER:?CLEAN_VER is required}"
: "${EXPECTED_SHA:?EXPECTED_SHA is required}"
: "${EXPECTED_DEVELOPER_ID:?EXPECTED_DEVELOPER_ID is required}"
: "${EXPECTED_CLI_SHA:?EXPECTED_CLI_SHA is required}"
: "${EXPECTED_DMG_SHA:?EXPECTED_DMG_SHA is required}"

REPO_SLUG="${REPO_SLUG:-1vk3y/nyxo}"
CLI_TAR="nyxo_${CLEAN_VER}_darwin_universal.tar.gz"
DMG_FILE="Nyxo-${CLEAN_VER}-universal.dmg"
BASE_URL="https://github.com/${REPO_SLUG}/releases/download/${RELEASE_TAG}"

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/nyxo-pub-verify.XXXXXX")"
MNT_DIR="$WORK_DIR/mnt"
cleanup() {
  if mount | grep -Fq "on ${MNT_DIR} "; then
    hdiutil detach "$MNT_DIR" -quiet || hdiutil detach "$MNT_DIR" -force -quiet || true
  fi
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

download_public() {
  local filename="$1"
  local url="${BASE_URL}/${filename}"
  local out="${WORK_DIR}/${filename}"
  local ok=0
  for attempt in 1 2 3 4 5 6; do
    if curl -fsSL --max-time 60 -o "$out" "$url"; then
      ok=1
      break
    fi
    sleep 5
  done
  if [ "$ok" -ne 1 ]; then
    echo "ERROR: unauthenticated public download failed for ${url}" >&2
    exit 1
  fi
}

echo "==> [Verify 1/5] Downloading public release assets without credentials..."
download_public "$CLI_TAR"
download_public "$DMG_FILE"
download_public "SHA256SUMS.txt"

echo "==> [Verify 2/5] Verifying SHA-256 checksums against SHA256SUMS.txt and rendered tap hashes..."
(cd "$WORK_DIR" && shasum -a 256 -c SHA256SUMS.txt)
GOT_CLI_SHA="$(shasum -a 256 "${WORK_DIR}/${CLI_TAR}" | awk '{print $1}')"
GOT_DMG_SHA="$(shasum -a 256 "${WORK_DIR}/${DMG_FILE}" | awk '{print $1}')"
if [ "$GOT_CLI_SHA" != "$EXPECTED_CLI_SHA" ]; then
  echo "ERROR: public CLI SHA-256 mismatch: got ${GOT_CLI_SHA}, expected ${EXPECTED_CLI_SHA}" >&2
  exit 1
fi
if [ "$GOT_DMG_SHA" != "$EXPECTED_DMG_SHA" ]; then
  echo "ERROR: public DMG SHA-256 mismatch: got ${GOT_DMG_SHA}, expected ${EXPECTED_DMG_SHA}" >&2
  exit 1
fi

echo "==> [Verify 3/5] Inspecting CLI binary commit SHA & Developer ID signature on both slices..."
CLI_DIR="$WORK_DIR/cli"
mkdir -p "$CLI_DIR"
tar -xzf "${WORK_DIR}/${CLI_TAR}" -C "$CLI_DIR"
CLI_BIN="$CLI_DIR/nyxo"
test -x "$CLI_BIN"

LIPO_OUT="$(lipo -info "$CLI_BIN")"
if [[ "$LIPO_OUT" != *"arm64"* ]] || [[ "$LIPO_OUT" != *"x86_64"* ]]; then
  echo "ERROR: CLI is not Universal2 (arm64 + x86_64): ${LIPO_OUT}" >&2
  exit 1
fi

codesign --verify --strict --verbose=2 "$CLI_BIN"
for arch in arm64 x86_64; do
  CS_INFO="$(codesign -dvv --arch="$arch" "$CLI_BIN" 2>&1)"
  if [[ "$CS_INFO" != *"Authority=${EXPECTED_DEVELOPER_ID}"* ]] || [[ "$CS_INFO" != *"(runtime)"* ]]; then
    echo "ERROR: CLI slice ${arch} signature does not match expected Developer ID '${EXPECTED_DEVELOPER_ID}' + Hardened Runtime" >&2
    printf '%s\n' "$CS_INFO" >&2
    exit 1
  fi
  SLICE_BIN="$WORK_DIR/nyxo-${arch}"
  lipo -thin "$arch" "$CLI_BIN" -output "$SLICE_BIN"
  BUILD_INFO="$(go version -m "$SLICE_BIN")"
  if [[ "$BUILD_INFO" != *"vcs.revision=${EXPECTED_SHA}"* ]]; then
    echo "ERROR: CLI slice ${arch} vcs.revision does not match tag commit ${EXPECTED_SHA}" >&2
    printf '%s\n' "$BUILD_INFO" >&2
    exit 1
  fi
  if [[ "$BUILD_INFO" == *"vcs.modified=true"* ]]; then
    echo "ERROR: CLI slice ${arch} reports vcs.modified=true" >&2
    exit 1
  fi
done

echo "==> [Verify 4/5] Verifying Apple notarization ticket & Nyxo.app signature inside DMG..."
xcrun stapler validate "${WORK_DIR}/${DMG_FILE}"

mkdir -p "$MNT_DIR"
hdiutil attach "${WORK_DIR}/${DMG_FILE}" -nobrowse -readonly -mountpoint "$MNT_DIR" >/dev/null
APP_PATH="$MNT_DIR/Nyxo.app"
test -d "$APP_PATH"

codesign --verify --deep --strict --verbose=2 "$APP_PATH"
APP_CS_INFO="$(codesign -dvv "$APP_PATH" 2>&1)"
if [[ "$APP_CS_INFO" != *"Authority=${EXPECTED_DEVELOPER_ID}"* ]] || [[ "$APP_CS_INFO" != *"(runtime)"* ]]; then
  echo "ERROR: Nyxo.app signature does not match expected Developer ID '${EXPECTED_DEVELOPER_ID}' + Hardened Runtime" >&2
  printf '%s\n' "$APP_CS_INFO" >&2
  exit 1
fi
spctl -a -vvv -t exec "$APP_PATH"

echo "==> [Verify 5/5] Confirming tarball CLI and DMG-embedded CLI are byte-identical..."
cmp -s "$CLI_BIN" "$APP_PATH/Contents/Resources/bin/nyxo"

echo "PASS: Public release ${RELEASE_TAG} verified (SHA-256, commit ${EXPECTED_SHA}, ${EXPECTED_DEVELOPER_ID}, Apple notarized)."
