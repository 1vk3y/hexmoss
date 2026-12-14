#!/usr/bin/env bash
set -euo pipefail

# Independently verifies release artifacts BEFORE updating 1vk3y/homebrew-hexmoss:
#   - VERIFY_MODE=public (default, formal release):
#       1. Downloads CLI tarball, DMG, and SHA256SUMS.txt WITHOUT authentication
#       2. Verifies SHA-256 checksums match both SHA256SUMS.txt and expected hashes
#       3. Verifies both CLI slices (arm64 + x86_64) record EXPECTED_SHA & vcs.modified=false
#       4. Verifies exact EXPECTED_DEVELOPER_ID + Hardened Runtime on CLI & Hexmoss.app
#       5. Verifies Apple notarization staple (xcrun stapler validate) & Gatekeeper (spctl)
#       6. Mounts DMG, confirms tarball CLI == DMG-embedded CLI, and cleanly unmounts DMG
#   - VERIFY_MODE=dry-run (unsigned dry-run CI):
#       Runs the exact same SHA-256, Universal2 VCS revision, DMG attach, byte-identical
#       CLI comparison, explicit detach, and temp cleanup against LOCAL_DIST_DIR.

VERIFY_MODE="${VERIFY_MODE:-public}"
if [ "$VERIFY_MODE" != "public" ] && [ "$VERIFY_MODE" != "dry-run" ]; then
  echo "ERROR: invalid VERIFY_MODE '${VERIFY_MODE}' (expected public or dry-run)" >&2
  exit 1
fi

: "${CLEAN_VER:?CLEAN_VER is required}"
: "${EXPECTED_SHA:?EXPECTED_SHA is required}"
: "${EXPECTED_CLI_SHA:?EXPECTED_CLI_SHA is required}"
: "${EXPECTED_DMG_SHA:?EXPECTED_DMG_SHA is required}"

if [ "$VERIFY_MODE" = "public" ]; then
  : "${RELEASE_TAG:?RELEASE_TAG is required}"
  : "${EXPECTED_DEVELOPER_ID:?EXPECTED_DEVELOPER_ID is required}"
else
  : "${LOCAL_DIST_DIR:?LOCAL_DIST_DIR is required in dry-run mode}"
  RELEASE_TAG="${RELEASE_TAG:-v${CLEAN_VER}}"
fi

REPO_SLUG="${REPO_SLUG:-1vk3y/hexmoss}"
CLI_TAR="hexmoss_${CLEAN_VER}_darwin_universal.tar.gz"
DMG_FILE="Hexmoss-${CLEAN_VER}-universal.dmg"
BASE_URL="https://github.com/${REPO_SLUG}/releases/download/${RELEASE_TAG}"

WORK_BASE="${TMPDIR:-/tmp}"
WORK_BASE="${WORK_BASE%/}"
WORK_DIR="$(mktemp -d "${WORK_BASE}/hexmoss-pub-verify.XXXXXX")"
WORK_DIR="$(cd "$WORK_DIR" && pwd -P)"
MNT_DIR="${WORK_DIR}/mnt"
DMG_ATTACHED=0
DMG_DEV=""

detach_dmg() {
  if [ "$DMG_ATTACHED" -eq 1 ]; then
    local target="${DMG_DEV:-$MNT_DIR}"
    local detached=0
    for attempt in 1 2 3; do
      if hdiutil detach "$target" -quiet 2>/dev/null; then
        detached=1
        break
      fi
      sleep 1
    done
    if [ "$detached" -ne 1 ]; then
      if hdiutil detach "$target" -force -quiet 2>/dev/null || hdiutil detach "$MNT_DIR" -force -quiet 2>/dev/null; then
        detached=1
      fi
    fi
    if [ "$detached" -ne 1 ]; then
      echo "ERROR: failed to detach mounted DMG (${target} / ${MNT_DIR})" >&2
      return 1
    fi
    DMG_ATTACHED=0
    DMG_DEV=""
  fi
}

cleanup() {
  local exit_code=$?
  trap - EXIT
  if [ "$DMG_ATTACHED" -eq 1 ]; then
    if ! detach_dmg; then
      [ "$exit_code" -eq 0 ] && exit_code=1
    fi
  fi
  if [ -d "$WORK_DIR" ]; then
    if ! rm -rf "$WORK_DIR"; then
      [ "$exit_code" -eq 0 ] && exit_code=1
    fi
  fi
  exit "$exit_code"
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

if [ "$VERIFY_MODE" = "public" ]; then
  echo "==> [Verify 1/5] Downloading public release assets without credentials..."
  download_public "$CLI_TAR"
  download_public "$DMG_FILE"
  download_public "SHA256SUMS.txt"
else
  echo "==> [Verify 1/5] Copying local unsigned dry-run artifacts from ${LOCAL_DIST_DIR}..."
  cp "${LOCAL_DIST_DIR}/${CLI_TAR}" "${WORK_DIR}/${CLI_TAR}"
  cp "${LOCAL_DIST_DIR}/${DMG_FILE}" "${WORK_DIR}/${DMG_FILE}"
  cp "${LOCAL_DIST_DIR}/SHA256SUMS.txt" "${WORK_DIR}/SHA256SUMS.txt"
fi

echo "==> [Verify 2/5] Verifying SHA-256 checksums against SHA256SUMS.txt and rendered tap hashes..."
(cd "$WORK_DIR" && shasum -a 256 -c SHA256SUMS.txt)
GOT_CLI_SHA="$(shasum -a 256 "${WORK_DIR}/${CLI_TAR}" | awk '{print $1}')"
GOT_DMG_SHA="$(shasum -a 256 "${WORK_DIR}/${DMG_FILE}" | awk '{print $1}')"
if [ "$GOT_CLI_SHA" != "$EXPECTED_CLI_SHA" ]; then
  echo "ERROR: CLI SHA-256 mismatch: got ${GOT_CLI_SHA}, expected ${EXPECTED_CLI_SHA}" >&2
  exit 1
fi
if [ "$GOT_DMG_SHA" != "$EXPECTED_DMG_SHA" ]; then
  echo "ERROR: DMG SHA-256 mismatch: got ${GOT_DMG_SHA}, expected ${EXPECTED_DMG_SHA}" >&2
  exit 1
fi

echo "==> [Verify 3/5] Inspecting CLI binary commit SHA & signature on both slices..."
CLI_DIR="$WORK_DIR/cli"
mkdir -p "$CLI_DIR"
tar -xzf "${WORK_DIR}/${CLI_TAR}" -C "$CLI_DIR"
CLI_BIN="$CLI_DIR/hexmoss"
test -x "$CLI_BIN"

LIPO_OUT="$(lipo -info "$CLI_BIN")"
if [[ "$LIPO_OUT" != *"arm64"* ]] || [[ "$LIPO_OUT" != *"x86_64"* ]]; then
  echo "ERROR: CLI is not Universal2 (arm64 + x86_64): ${LIPO_OUT}" >&2
  exit 1
fi

if [ "$VERIFY_MODE" = "public" ]; then
  codesign --verify --strict --verbose=2 "$CLI_BIN"
fi
for arch in arm64 x86_64; do
  if [ "$VERIFY_MODE" = "public" ]; then
    CS_INFO="$(codesign -dvv --arch="$arch" "$CLI_BIN" 2>&1)"
    if [[ "$CS_INFO" != *"Authority=${EXPECTED_DEVELOPER_ID}"* ]] || [[ "$CS_INFO" != *"(runtime)"* ]]; then
      echo "ERROR: CLI slice ${arch} signature does not match expected Developer ID '${EXPECTED_DEVELOPER_ID}' + Hardened Runtime" >&2
      printf '%s\n' "$CS_INFO" >&2
      exit 1
    fi
  fi
  SLICE_BIN="$WORK_DIR/hexmoss-${arch}"
  lipo -thin "$arch" "$CLI_BIN" -output "$SLICE_BIN"
  BUILD_INFO="$(go version -m "$SLICE_BIN")"
  if [[ "$BUILD_INFO" != *"vcs.revision=${EXPECTED_SHA}"* ]]; then
    echo "ERROR: CLI slice ${arch} vcs.revision does not match commit ${EXPECTED_SHA}" >&2
    printf '%s\n' "$BUILD_INFO" >&2
    exit 1
  fi
  if [[ "$BUILD_INFO" == *"vcs.modified=true"* ]]; then
    echo "ERROR: CLI slice ${arch} reports vcs.modified=true" >&2
    exit 1
  fi
done

echo "==> [Verify 4/5] Mounting DMG and inspecting Hexmoss.app..."
if [ "$VERIFY_MODE" = "public" ]; then
  xcrun stapler validate "${WORK_DIR}/${DMG_FILE}"
fi

mkdir -p "$MNT_DIR"
ATTACH_OUT="$(hdiutil attach "${WORK_DIR}/${DMG_FILE}" -nobrowse -readonly -mountpoint "$MNT_DIR")"
DMG_ATTACHED=1
DMG_DEV="$(printf '%s\n' "$ATTACH_OUT" | awk '$1 ~ /^\/dev\/disk/ {print $1; exit}')"

APP_PATH="$MNT_DIR/Hexmoss.app"
test -d "$APP_PATH"

if [ "$VERIFY_MODE" = "public" ]; then
  xcrun stapler validate "$APP_PATH"
  codesign --verify --deep --strict --verbose=2 "$APP_PATH"
  APP_CS_INFO="$(codesign -dvv "$APP_PATH" 2>&1)"
  if [[ "$APP_CS_INFO" != *"Authority=${EXPECTED_DEVELOPER_ID}"* ]] || [[ "$APP_CS_INFO" != *"(runtime)"* ]]; then
    echo "ERROR: Hexmoss.app signature does not match expected Developer ID '${EXPECTED_DEVELOPER_ID}' + Hardened Runtime" >&2
    printf '%s\n' "$APP_CS_INFO" >&2
    exit 1
  fi
  spctl -a -vvv -t exec "$APP_PATH"
fi

echo "==> [Verify 5/5] Confirming tarball CLI and DMG-embedded CLI are byte-identical & detaching DMG..."
cmp -s "$CLI_BIN" "$APP_PATH/Contents/Resources/bin/hexmoss"

detach_dmg
if [ -d "$APP_PATH" ]; then
  echo "ERROR: DMG mountpoint still contains Hexmoss.app after detach (${MNT_DIR})" >&2
  exit 1
fi

if [ "$VERIFY_MODE" = "public" ]; then
  echo "PASS: Public release ${RELEASE_TAG} verified (SHA-256, commit ${EXPECTED_SHA}, ${EXPECTED_DEVELOPER_ID}, Apple notarized, DMG cleanly unmounted)."
else
  echo "PASS: Unsigned dry-run ${RELEASE_TAG} verified (SHA-256, commit ${EXPECTED_SHA}, DMG mounted & cleanly unmounted)."
fi
