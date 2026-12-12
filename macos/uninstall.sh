#!/usr/bin/env bash
set -euo pipefail

APP_DST="/Applications/Hexmoss.app"
PLIST_PATH="$HOME/Library/LaunchAgents/dev.hexmoss.app.plist"
uid="$(id -u)"

echo "Stopping Hexmoss..."
pkill -x Hexmoss 2>/dev/null || true

if [ -f "$PLIST_PATH" ]; then
  launchctl bootout "gui/$uid/dev.hexmoss.app" 2>/dev/null || true
  rm -f "$PLIST_PATH"
  echo "Removed LaunchAgent: $PLIST_PATH"
fi

if [ -d "$APP_DST" ]; then
  rm -rf "$APP_DST"
  echo "Removed application: $APP_DST"
fi

echo "Uninstalled Hexmoss.app (your config at ~/.config/hexmoss/config.json and profile at ~/.cache/hexmoss/profile.json were preserved)."
