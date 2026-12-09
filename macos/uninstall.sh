#!/usr/bin/env bash
set -euo pipefail

APP_DST="/Applications/Nyxo.app"
PLIST_PATH="$HOME/Library/LaunchAgents/dev.nyxo.app.plist"
uid="$(id -u)"

echo "Stopping Nyxo..."
pkill -x Nyxo 2>/dev/null || true

if [ -f "$PLIST_PATH" ]; then
  launchctl bootout "gui/$uid/dev.nyxo.app" 2>/dev/null || true
  rm -f "$PLIST_PATH"
  echo "Removed LaunchAgent: $PLIST_PATH"
fi

if [ -d "$APP_DST" ]; then
  rm -rf "$APP_DST"
  echo "Removed application: $APP_DST"
fi

echo "Uninstalled Nyxo.app (your config at ~/.config/nyxo/config.json and profile at ~/.cache/nyxo/profile.json were preserved)."
