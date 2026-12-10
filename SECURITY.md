# Security Policy

## Supported Versions

Security fixes are maintained on the latest release branch (`main`).

## Security Model & Scope

Nyxo processes untrusted inputs from several boundaries that we treat as security-critical:

1. **External Species Packs & DLC Archives (`~/.config/nyxo/packs`, `.nyxodlc.zip`)**:
   - Strict prevention of Zip Slip path traversal, symlink extraction, disallowed executable file types, oversize archives (> 16 MiB), and ANSI/terminal escape injection.
2. **Cryptographic P2P Trades (`NXO1` / `NXA1` / `NXF1` & LAN Rooms)**:
   - Ed25519 signature verification, Commit-Reveal replay protection, and safe sandbox validation of transferred custom species packs.
3. **BYOK API Keys (`nyxo forge`)**:
   - API keys are stored in macOS Keychain or read from user-configured environment variables; keys must never be written in plaintext to `forge.json`, logs, or exported packs.
4. **Upstream CLI Hooks (`nyxo emit`)**:
   - Bounded stdin reads, input sanitization, and atomic file writes with `0600` permissions.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report vulnerabilities privately via **GitHub Security Advisories** ("Security → Advisories → Report a vulnerability") on `1vk3y/nyxo`, including:
- Affected component and version (`nyxo version`)
- Minimal reproduction steps or proof-of-concept payload
- Potential impact assessment

We aim to acknowledge reports within 72 hours and coordinate a patched release before public disclosure.
