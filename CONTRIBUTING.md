# Contributing to Hexmoss

Thank you for your interest in contributing to **Hexmoss**! Whether you are improving terminal compatibility, refining habitat physics, adding a new AI coding CLI adapter, or sharing original pixel creatures, we welcome thoughtful contributions.

## Development Setup (macOS 13+)

Requirements:
- Go (version specified in `go.mod`)
- Xcode Command Line Tools (`swiftc`, `codesign`, `lipo`)

```bash
# Run formatting, vet, and unit tests
make test

# Run race detector
make test-race

# Build local CLI + Hexmoss.app bundle
make build-cli
make build-app

# Install locally to ~/.local/bin/hexmoss and /Applications/Hexmoss.app
make install
```

## Coding & Verification Guidelines

1. **Pure Go & Native AppKit**: Keep the Go CLI dependency-light and `CGO_ENABLED=0` friendly; keep `Hexmoss.app` pure Swift + AppKit with zero Electron/WebView bloat.
2. **Zero Screen Recording Permissions**: Terminal tracking and text-terrain interaction must rely on Accessibility / Apple Events / Window metadata—never screen capture APIs.
3. **Strict Sandbox Safety**: All external JSON packs, Forge outputs, trade payloads, and `.hexmossdlc.zip` archives must be validated against path traversal, symlinks, ANSI/control injection, and size bounds before loading.
4. **Tests Required**: Include unit tests for any new CLI subcommand, adapter schema, sprite validator rule, or DLC/trade feature. Always run `gofmt -l .`, `make test`, and `./macos/build.sh` before opening a PR.

## Licensing

- Source code contributions are licensed under **[GNU AGPL-3.0-only](LICENSE)**.
- Community pixel-art packs submitted to the Community Egg Pool follow **[COMMUNITY_POOL_POLICY.md](COMMUNITY_POOL_POLICY.md)** (`CC-BY-4.0` with permanent Ed25519 attribution and strict zero-IP-infringement rules).
- Official Core Atlas artwork under `pkg/sprite/packs/` and Hexmoss branding remain governed by **[ASSETS_LICENSE.md](ASSETS_LICENSE.md)**.
