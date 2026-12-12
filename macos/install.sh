#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_SRC="$SCRIPT_DIR/build/Hexmoss.app"
APP_DST="/Applications/Hexmoss.app"
PLIST_PATH="$HOME/Library/LaunchAgents/dev.hexmoss.app.plist"
AUTOSTART=0

for arg in "$@"; do
  case "$arg" in
    --autostart) AUTOSTART=1 ;;
    -h|--help)
      echo "Usage: $0 [--autostart]"
      echo "  Builds Hexmoss.app from source, installs to /Applications/Hexmoss.app,"
      echo "  and optionally registers a macOS LaunchAgent for silent login startup."
      exit 0
      ;;
    *)
      echo "Unknown flag: $arg" >&2
      exit 2
      ;;
  esac
done

"$SCRIPT_DIR/build.sh"

echo "Stopping any running Hexmoss instance..."
pkill -x Hexmoss 2>/dev/null || true
sleep 0.5

echo "Installing to $APP_DST..."
rm -rf "$APP_DST"
cp -R "$APP_SRC" "$APP_DST"

if [ "$AUTOSTART" -eq 1 ]; then
  mkdir -p "$HOME/Library/LaunchAgents"
  cat > "$PLIST_PATH" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>dev.hexmoss.app</string>
    <key>ProgramArguments</key>
    <array>
        <string>/Applications/Hexmoss.app/Contents/MacOS/Hexmoss</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <false/>
    <key>ProcessType</key>
    <string>Interactive</string>
</dict>
</plist>
EOF
  chmod 644 "$PLIST_PATH"
  uid="$(id -u)"
  launchctl bootout "gui/$uid/dev.hexmoss.app" 2>/dev/null || true
  launchctl bootstrap "gui/$uid" "$PLIST_PATH" 2>/dev/null || true
  echo "Registered login LaunchAgent: $PLIST_PATH"
fi

sleep 0.5
if ! pgrep -x Hexmoss >/dev/null 2>&1; then
  echo "Launching $APP_DST (background, no focus steal)..."
  open -g "$APP_DST"
fi
echo "Done! Hexmoss is running in your menu bar."
