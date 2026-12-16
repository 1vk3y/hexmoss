#!/usr/bin/env python3
"""
Repeatable offline macOS Go-CLI <-> Swift end-to-end regression suite for Hexmoss.

Covers:
  - J-01 / I-01: Unified iTerm2 Automation authorization gate across all queues
                 (query, selectSession, text scan), cross-queue -1743 denial
                 propagation, queued task invalidation, hold-deny / hold-disable
                 / hold-bounce concurrency, retry after denial, and default-off
                 zero-AppleScript invariant.
  - J-02 / I-07: Legacy Codex approval payloads (string/array/object commands)
                 never leak env vars, command text, or paths into state.json,
                 session mirrors, menu titles, or approval pills; trusted tool
                 labels for Gemini/Claude/Codex/OpenCode remain preserved.
  - J-03 / I-03: Strict Go upstream validation of terminal locators BEFORE any
                 lossy sanitization/truncation, invalid-vs-absent preservation
                 end-to-end into Swift (invalid UUID never falls back to TTY),
                 and strict UUID-first precedence.
  - J-04 / I-05: Collision-free, case-sensitive, full-length logical session
                 identity across Go file keys and Swift scanner/menu/badge/click
                 (64-char prefix + 65th diff, trailing '-' / '_', APFS case
                 sensitivity, shared terminal pane, Stop(A) preserving B, and
                 7/7 menu reachability via overflow submenu).
  - I-02 / I-04 / I-06: Workspace privacy, agy title fallback, stale menu row
                 no-jump, and StateScannerEngine signature/heartbeat coalescing.

Uses only synthetic data and in-memory mocks. Never touches real Keychain,
network endpoints, or real osascript / iTerm2.
"""

import datetime
import hashlib
import json
import os
import re
import shutil
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def extract_swift_func(src: str, header: str) -> str:
    start = src.index(header)
    depth = 0
    started = False
    i = start
    while i < len(src):
        ch = src[i]
        if ch == "{":
            depth += 1
            started = True
        elif ch == "}":
            depth -= 1
            if started and depth == 0:
                return src[start : i + 1]
        i += 1
    raise RuntimeError(f"Unclosed Swift function for {header!r}")


def main() -> int:
    tmp = Path(tempfile.mkdtemp(prefix="hexmoss-macos-regressions-"))
    try:
        # 1. Build fresh Go CLI into tmp
        cli = tmp / "hexmoss"
        subprocess.run(
            ["go", "build", "-o", str(cli), "./cmd/hexmoss"],
            cwd=REPO,
            check=True,
        )

        # ------------------------------------------------------------------
        # Stage A: Real Go CLI end-to-end fixtures for J-02, J-03, J-04, I-02
        # ------------------------------------------------------------------
        print("[1/3] Running Go CLI end-to-end fixtures (J-02, J-03, J-04, I-02, I-07)...")

        def run_emit(
            state_path: Path,
            src: str,
            payload,
            *,
            term_sid=None,
            term_program: str = "iTerm.app",
            extra_args=(),
            cwd: Path = tmp,
            home: Path | None = None,
        ):
            env = dict(os.environ)
            env["HEXMOSS_NO_HOST_DETECT"] = "1"
            env["XDG_CONFIG_HOME"] = str(tmp / "xdg-cfg")
            env["XDG_CACHE_HOME"] = str(tmp / "xdg-cache")
            env["TERM_PROGRAM"] = term_program
            for k in ("ITERM_SESSION_ID", "TERM_SESSION_ID", "WEZTERM_PANE", "KITTY_WINDOW_ID", "TMUX_PANE"):
                env.pop(k, None)
            if term_sid is not None:
                env["ITERM_SESSION_ID"] = term_sid
            if home is not None:
                env["HOME"] = str(home)
                env["CFFIXED_USER_HOME"] = str(home)
            r = subprocess.run(
                [str(cli), "emit", "--from", src, "--state-file", str(state_path)] + list(extra_args),
                input=json.dumps(payload) if payload is not None else "",
                env=env,
                cwd=str(cwd),
                text=True,
                capture_output=True,
                check=True,
                timeout=15,
            )
            return json.loads(state_path.read_text()), r.stdout.strip()

        # J-02 fixtures (string, array, object commands + trusted tools)
        j02_dir = tmp / "j02"
        j02_dir.mkdir()
        j02_payloads = [
            ("str-env", {"type": "exec-approval-request", "thread-id": "t-1", "command": "DEMO_KEY=OX17 task", "cwd": "/work/demo"}),
            ("str-abs", {"type": "exec-approval-request", "thread-id": "t-1", "command": "/Users/Example/bin/demo --flag", "cwd": "/work/demo"}),
            ("str-cmd", {"type": "approval-requested", "thread-id": "t-1", "command": "make test", "cwd": "/work/demo"}),
            ("arr-env", {"type": "exec-approval-request", "thread-id": "t-1", "command": ["DEMO_KEY=OX17", "task"], "cwd": "/work/demo"}),
            ("arr-abs", {"type": "apply-patch-approval-request", "thread-id": "t-1", "command": ["/Users/Example/bin/demo", "--flag"], "cwd": "/work/demo"}),
            ("obj-env", {"type": "exec-approval-request", "thread-id": "t-1", "command": {"command": "DEMO_KEY=OX17 task"}, "cwd": "/work/demo"}),
            ("obj-abs", {"type": "exec-approval-request", "thread-id": "t-1", "command": {"cmd": "/Users/Example/bin/demo"}, "cwd": "/work/demo"}),
            # K-02 relative path, tilde, and namespace-combination tool_name filters
            ("k02-rel-dot", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "./bin/demo", "cwd": "/work/demo"}),
            ("k02-rel-dir", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "tools/build", "cwd": "/work/demo"}),
            ("k02-tilde", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "dev~old", "cwd": "/work/demo"}),
            ("k02-abs-tool", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "/Users/Demo/bin/test", "cwd": "/work/demo"}),
            ("k02-ns-env", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "TEST=DEMO__example", "cwd": "/work/demo"}),
            ("k02-ns-path", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "dir/sub__example", "cwd": "/work/demo"}),
            # L-04 control characters & whitespace in tool_name (modern & legacy Codex)
            ("l04-mod-sp", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "make test", "cwd": "/work/demo"}),
            ("l04-mod-tab", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "make\ttest", "cwd": "/work/demo"}),
            ("l04-mod-lf", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "make\ntest", "cwd": "/work/demo"}),
            ("l04-mod-crlf", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "make\r\ntest", "cwd": "/work/demo"}),
            ("l04-mod-cmdtab", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "bash\t-c\tDEMO", "cwd": "/work/demo"}),
            ("l04-mod-esc", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "\x1b[31mBash\x1b[0m", "cwd": "/work/demo"}),
            ("l04-mod-leadsp", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": " Bash", "cwd": "/work/demo"}),
            ("l04-mod-trailsp", {"hook_event_name": "PermissionRequest", "thread_id": "t-1", "tool_name": "Bash ", "cwd": "/work/demo"}),
            ("l04-leg-tab", {"type": "exec-approval-request", "thread-id": "t-1", "tool_name": "make\ttest", "cwd": "/work/demo"}),
            ("l04-leg-lf", {"type": "exec-approval-request", "thread-id": "t-1", "tool_name": "make\ntest", "cwd": "/work/demo"}),
            ("l04-leg-crlf", {"type": "exec-approval-request", "thread-id": "t-1", "tool_name": "make\r\ntest", "cwd": "/work/demo"}),
            ("l04-leg-cmdtab", {"type": "exec-approval-request", "thread-id": "t-1", "tool_name": "bash\t-c\tDEMO", "cwd": "/work/demo"}),
        ]
        j02_files = []
        for name, payload in j02_payloads:
            sp = j02_dir / name / "state.json"
            ev, _ = run_emit(sp, "codex", payload, term_sid="w1t1p1:AA-BB")
            mirrors = list((sp.parent / "sessions").glob("*.json"))
            assert len(mirrors) == 1 and mirrors[0].read_bytes() == sp.read_bytes(), (name, mirrors)
            assert stat.S_IMODE(sp.stat().st_mode) == 0o600
            raw_disk = sp.read_text()
            assert ev.get("label") == "approve?", (name, ev)
            for forbidden in ("DEMO_KEY", "OX17", "/Users/Example", "/Users/Demo", "./bin/demo", "tools/build", "dev~old", "TEST=DEMO", "example", "make", "maketest", "bash-cDEMO", "DEMO"):
                assert forbidden not in raw_disk, (name, forbidden, raw_disk)
            j02_files.append(str(sp))

        # Trusted tool labels remain preserved across adapters
        for src_name, payload, want_lbl in [
            ("gemini", {"hook_event_name": "Notification", "notification_type": "permission", "tool_name": "Write", "cwd": "/work/demo"}, "Write"),
            ("claude", {"hook_event_name": "PermissionRequest", "session_id": "c-1", "tool_name": "Edit", "cwd": "/work/demo"}, "Edit"),
            ("codex", {"hook_event_name": "PermissionRequest", "thread_id": "x-1", "tool_name": "Bash", "cwd": "/work/demo"}, "Bash"),
            ("opencode", {"type": "permission.asked", "properties": {"sessionID": "o-1", "tool": "read", "directory": "/work/demo"}}, "read"),
        ]:
            sp = j02_dir / f"trusted-{src_name}" / "state.json"
            ev, _ = run_emit(sp, src_name, payload, term_sid="w1t1p1:AA-BB")
            assert ev.get("label") == want_lbl, (src_name, ev)

        # J-03 fixtures (CLI -> JSON -> Swift end-to-end with valid TTY attached!)
        j03_dir = tmp / "j03"
        j03_dir.mkdir()
        j03_cases = [
            ("valid", "w1t1p1:AA-BB", True, False, "AA-BB"),
            ("newline", "w1t1p1:AA-\nBB", False, True, "!invalid"),
            ("ansi", "w1t1p1:AA-\x1b[31mBB\x1b[0m", False, True, "!invalid"),
            ("space", "w1t1p1:AA- BB", False, True, "!invalid"),
            ("oversized97", "w1t1p1:" + ("A" * 97), False, True, "!invalid"),
            ("whitespace-only", "   ", False, True, "!invalid"),
            ("empty-suffix", "w1t1p1:", False, True, "!invalid"),
            ("absent", None, True, False, None),
        ]
        j03_manifest = []
        for idx, (name, raw_sid, expect_ok, expect_invalid, expect_stored) in enumerate(j03_cases):
            sp = j03_dir / f"case-{idx}-{name}" / "state.json"
            ev, _ = run_emit(
                sp,
                "codex",
                {"hook_event_name": "PermissionRequest", "thread_id": f"j03-{idx}", "tool_name": "Edit", "cwd": "/work/demo"},
                term_sid=raw_sid,
            )
            assert bool(ev.get("terminal_session_id_invalid", False)) == expect_invalid, (name, ev)
            assert ev.get("terminal_session_id") == expect_stored, (name, ev)
            # Inject a valid TTY to verify invalid UUID NEVER falls back to TTY, while absent UUID DOES use TTY!
            ev["terminal_tty"] = "/dev/ttys001"
            ev_path = j03_dir / f"swift-j03-{idx}.json"
            ev_path.write_text(json.dumps(ev))
            j03_manifest.append(
                {
                    "name": name,
                    "path": str(ev_path),
                    "expectOK": expect_ok,
                    "expectUUID": expect_stored == "AA-BB",
                    "expectTTY": name == "absent",
                }
            )
        (j03_dir / "manifest.json").write_text(json.dumps(j03_manifest))

        # J-04 fixtures (ALL 4 collision pairs on real APFS + Stop(A) preserves B)
        j04_dir = tmp / "j04"
        j04_dir.mkdir()
        j04_pairs = [
            ("long64", "a" * 64 + "1", "a" * 64 + "2"),
            ("trailing-dash", "thread-x", "thread-x-"),
            ("trailing-uscore", "thread-z", "thread-z_"),
            ("case-apfs", "aZ123", "az123"),
        ]
        j04_dirs = []
        for pname, id_a, id_b in j04_pairs:
            pdir = j04_dir / pname
            sp = pdir / "state.json"
            # Both A and B emit waiting_approval sharing ONE terminal session ID!
            run_emit(sp, "codex", {"hook_event_name": "PermissionRequest", "thread_id": id_a, "tool_name": "Edit", "cwd": "/work/proj-a"}, term_sid="w1t1p1:SHARED-TT")
            run_emit(sp, "codex", {"hook_event_name": "PermissionRequest", "thread_id": id_b, "tool_name": "Bash", "cwd": "/work/proj-b"}, term_sid="w1t1p1:SHARED-TT")
            mirrors = sorted(p.name for p in (pdir / "sessions").glob("*.json"))
            assert len(mirrors) == 2, (pname, mirrors)
            assert all(m == m.lower() for m in mirrors), (pname, mirrors)
            # Snapshot both-pending state for Swift verification
            both_dir = j04_dir / f"{pname}-both"
            shutil.copytree(pdir, both_dir)
            # Now Stop(A) -> only A clears, B remains waiting_approval!
            run_emit(sp, "codex", {"hook_event_name": "Stop", "thread_id": id_a, "cwd": "/work/proj-a"}, term_sid="w1t1p1:SHARED-TT")
            loaded = [json.loads(p.read_text()) for p in (pdir / "sessions").glob("*.json")]
            states = sorted((m["workspace"], m["state"]) for m in loaded)
            assert states == [("proj-a", "idle"), ("proj-b", "waiting_approval")], (pname, states)
            j04_dirs.append({"name": pname, "bothDir": str(both_dir), "afterStopDir": str(pdir)})
        (j04_dir / "manifest.json").write_text(json.dumps(j04_dirs))

        # K-03 fixtures: invalid-UUID A vs absent-UUID B sharing /dev/ttys001 (no logical session_id)
        k03_dir = tmp / "k03"
        k03_dir.mkdir()
        ws_a = tmp / "ws" / "proj-a"; ws_a.mkdir(parents=True, exist_ok=True)
        ws_b = tmp / "ws" / "proj-b"; ws_b.mkdir(parents=True, exist_ok=True)
        ev_k03_a, _ = run_emit(k03_dir / "seq1-a" / "state.json", "codex", None, term_sid="w1t1p1:AA-\nBB", extra_args=("--state", "approval"), cwd=ws_a)
        ev_k03_b, _ = run_emit(k03_dir / "seq1-b" / "state.json", "claude", None, term_sid=None, extra_args=("--state", "approval"), cwd=ws_b)
        ev_k03_a["terminal_tty"] = "/dev/ttys001"
        ev_k03_b["terminal_tty"] = "/dev/ttys001"
        (k03_dir / "ev-a.json").write_text(json.dumps(ev_k03_a))
        (k03_dir / "ev-b.json").write_text(json.dumps(ev_k03_b))

        # K-04 fixtures: fresh (10s-old, actively waiting_approval) v0.8.1 & 15d4c02 legacy mirrors upgraded by new CLI
        k04_dir = tmp / "k04"
        k04_dir.mkdir()
        ts_old = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=10)).strftime("%Y-%m-%dT%H:%M:%S.%fZ")
        legacy_json = json.dumps({
            "version": 1,
            "source": "codex",
            "state": "waiting_approval",
            "session_id": "case-123",
            "terminal_session_id": "ABC-001",
            "terminal_tty": "/dev/ttys001",
            "terminal_program": "iTerm.app",
            "workspace": "demo",
            "label": "Bash",
            "updated_at": ts_old,
        })
        # Case 1: v0.8.1 approval + new CLI repeat approval -> must be 1 pending
        c1 = k04_dir / "v081-repeat"
        (c1 / "sessions").mkdir(parents=True)
        (c1 / "sessions" / "ABC-001.json").write_text(legacy_json)
        run_emit(c1 / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "case-123", "tool_name": "Bash", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # Case 2: v0.8.1 approval + new CLI Stop -> must be 0 pending
        c2 = k04_dir / "v081-stop"
        (c2 / "sessions").mkdir(parents=True)
        (c2 / "sessions" / "ABC-001.json").write_text(legacy_json)
        run_emit(c2 / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": "case-123", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # Case 3: 15d4c02 approval + new CLI Stop -> must be 0 pending
        c3 = k04_dir / "15d4-stop"
        (c3 / "sessions").mkdir(parents=True)
        (c3 / "sessions" / "codex__case-123.json").write_text(legacy_json)
        run_emit(c3 / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": "case-123", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # Case 4: Read-only legacy/sessions/ (not pruned by Go) + new CLI Stop -> Swift SHA-256 dedup MUST yield 0 pending!
        c4 = k04_dir / "readonly-legacy-stop"
        (c4 / "legacy" / "sessions").mkdir(parents=True)
        (c4 / "legacy" / "sessions" / "ABC-001.json").write_text(legacy_json)
        run_emit(c4 / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": "case-123", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # Case 5: Read-only legacy/sessions/ + new CLI repeat approval -> Swift dedup MUST yield 1 pending!
        c5 = k04_dir / "readonly-legacy-repeat"
        (c5 / "legacy" / "sessions").mkdir(parents=True)
        (c5 / "legacy" / "sessions" / "ABC-001.json").write_text(legacy_json)
        run_emit(c5 / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "case-123", "tool_name": "Bash", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # Case 6: Truncated 64-char legacy mirror + two new 65-char sessions -> neither new session falsely merged!
        c6 = k04_dir / "truncated-legacy"
        (c6 / "legacy" / "sessions").mkdir(parents=True)
        trunc_json = json.dumps({
            "version": 1, "source": "codex", "state": "waiting_approval",
            "session_id": "a" * 64, "terminal_session_id": "ABC-001", "workspace": "legacy",
            "label": "Bash", "updated_at": ts_old,
        })
        (c6 / "legacy" / "sessions" / "ABC-001.json").write_text(trunc_json)
        run_emit(c6 / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "a" * 64 + "1", "tool_name": "Edit", "cwd": "/work/new-1"}, term_sid="w1t1p1:ABC-001")
        run_emit(c6 / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "a" * 64 + "2", "tool_name": "Bash", "cwd": "/work/new-2"}, term_sid="w1t1p1:ABC-001")

        # L-01 / L-02 / L-03 fixtures
        l_dir = tmp / "l_cases"
        l_dir.mkdir()
        ts_t1 = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=15)).strftime("%Y-%m-%dT%H:%M:%S.%fZ")
        ts_t2 = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=5)).strftime("%Y-%m-%dT%H:%M:%S.%fZ")

        def canonical_digest(src: str, raw_sid: str) -> str:
            return hashlib.sha256(f"{src}\x00{raw_sid}".encode("utf-8")).hexdigest()[:32]

        def make_legacy_ev(sid: str, state: str = "waiting_approval", ts: str = ts_t1, ws: str = "legacy-a") -> str:
            return json.dumps({
                "version": 1, "source": "codex", "state": state, "session_id": sid,
                "terminal_session_id": "ABC-001", "terminal_tty": "/dev/ttys001",
                "terminal_program": "iTerm.app", "workspace": ws,
                "label": "Bash" if state == "waiting_approval" else "",
                "updated_at": ts,
            })

        def make_canonical_ev(sid: str, state: str, ts: str, ws: str = "demo") -> str:
            h = canonical_digest("codex", sid)
            return json.dumps({
                "version": 1, "source": "codex", "state": state,
                "session_id": sid.strip()[:64], "session_key": f"lsid:codex:{h}",
                "terminal_session_id": "ABC-001", "terminal_tty": "/dev/ttys001",
                "terminal_program": "iTerm.app", "workspace": ws,
                "label": "Bash" if state == "waiting_approval" else "",
                "updated_at": ts,
            })

        # L-01: Display-sanitized ID collision MUST NOT prune distinct legacy A
        for cname, leg_sid, new_sid in [
            ("l01-62a-sp-B", "a" * 62, "a" * 62 + "  B"),
            ("l01-trail-sp", "case-123", "case-123 "),
            ("l01-62a-BBB", "a" * 62, "a" * 62 + "BBB"),
        ]:
            d = l_dir / cname
            (d / "sessions").mkdir(parents=True)
            v081_path = d / "sessions" / "ABC-001.json"
            v15d_path = d / "sessions" / f"codex__{leg_sid}.json"
            v081_path.write_text(make_legacy_ev(leg_sid, ws="legacy-a"))
            v15d_path.write_text(make_legacy_ev(leg_sid, ws="legacy-a"))
            run_emit(d / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": new_sid, "cwd": "/work/new-b"}, term_sid="w1t1p1:ABC-001")
            assert v081_path.exists() and v15d_path.exists(), (cname, "distinct legacy mirror falsely pruned!")

        # L-02: Canonical mirror write failure MUST preserve existing legacy mirror (both v0.8.1 & 15d4c02)
        canon_case123 = f"lsid_codex_{canonical_digest('codex', 'case-123')}.json"
        for cname, leg_fname in [("l02-v081-fail", "ABC-001.json"), ("l02-15d4-fail", "codex__case-123.json")]:
            d = l_dir / cname
            (d / "sessions").mkdir(parents=True)
            leg_path = d / "sessions" / leg_fname
            leg_path.write_text(make_legacy_ev("case-123", ws="legacy-a"))
            (d / "state.json").write_text(make_legacy_ev("case-123", ws="legacy-a"))
            # Block the canonical mirror target with a directory so atomic mirror write fails!
            (d / "sessions" / canon_case123).mkdir()
            run_emit(d / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "case-123", "tool_name": "Bash", "cwd": "/work/legacy-a"}, term_sid="w1t1p1:ABC-001")
            assert leg_path.is_file(), (cname, "legacy mirror deleted despite failed canonical write!")
            valid_mirrors = [p for p in (d / "sessions").glob("*.json") if p.is_file()]
            assert len(valid_mirrors) == 1, (cname, valid_mirrors)
            # Emit second distinct approval B -> overwrites state.json; BOTH A (preserved legacy) and B must remain pending!
            run_emit(d / "state.json", "codex", {"hook_event_name": "PermissionRequest", "thread_id": "other-999", "tool_name": "Edit", "cwd": "/work/proj-b"}, term_sid="w1t1p1:ABC-002")

        # L-03: Primary state.json fallback MUST NOT resurrect cleared approvals
        # L-03 Case 1: old approval -> new Stop
        l3_1 = l_dir / "l03-old-app-new-stop"
        (l3_1 / "sessions").mkdir(parents=True)
        (l3_1 / "sessions" / "ABC-001.json").write_text(make_legacy_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_1 / "state.json").write_text(make_legacy_ev("case-123", "waiting_approval", ts_t1, "demo"))
        run_emit(l3_1 / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": "case-123", "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
        # L-03 Case 2a: new approval (T1) in state.json & canonical mirror + legacy newer Stop (T2 > T1) in sessions/
        l3_2a = l_dir / "l03-new-app-legacy-stop-same"
        (l3_2a / "sessions").mkdir(parents=True)
        (l3_2a / "state.json").write_text(make_canonical_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_2a / "sessions" / canon_case123).write_text(make_canonical_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_2a / "sessions" / "ABC-001.json").write_text(make_legacy_ev("case-123", "idle", ts_t2, "demo"))
        # L-03 Case 2b: new approval (T1) in primary dir + legacy newer Stop (T2 > T1) in read-only legacy/ dir
        l3_2b = l_dir / "l03-new-app-legacy-stop-dir"
        (l3_2b / "sessions").mkdir(parents=True)
        (l3_2b / "legacy" / "sessions").mkdir(parents=True)
        (l3_2b / "state.json").write_text(make_canonical_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_2b / "sessions" / canon_case123).write_text(make_canonical_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_2b / "legacy" / "sessions" / "ABC-001.json").write_text(make_legacy_ev("case-123", "idle", ts_t2, "demo"))
        (l3_2b / "legacy" / "state.json").write_text(make_legacy_ev("case-123", "idle", ts_t2, "demo"))
        # L-03 Case 3: exact same timestamp (T1 == T1), legacy state.json waiting_approval + canonical mirror Stop
        l3_3 = l_dir / "l03-same-ts-legacy-state-new-stop"
        (l3_3 / "sessions").mkdir(parents=True)
        (l3_3 / "state.json").write_text(make_legacy_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l3_3 / "sessions" / canon_case123).write_text(make_canonical_ev("case-123", "idle", ts_t1, "demo"))
        # Also save a pre-Stop approval snapshot for L-03 stale menu item click verification
        (l_dir / "pre-stop-approval.json").write_text(make_canonical_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l_dir / "legacy-approval.json").write_text(make_legacy_ev("case-123", "waiting_approval", ts_t1, "demo"))
        (l_dir / "canonical-stop.json").write_text(make_canonical_ev("case-123", "idle", ts_t1, "demo"))

        # M-02 fixtures: sub-millisecond (microsecond & nanosecond) + exact tie + timezone offset ordering
        m_dir = tmp / "m_cases"
        m_dir.mkdir()
        base_dt = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=10)).replace(microsecond=0)
        base_sec = base_dt.strftime("%Y-%m-%dT%H:%M:%S")
        plus8_sec = (base_dt + datetime.timedelta(hours=8)).strftime("%Y-%m-%dT%H:%M:%S")
        m02_specs = [
            # (name, state_json_str, mirror_json_str, expect_pending)
            # 1. Forward +1ms (canonical approval vs legacy Stop) -> 0
            ("m02-fwd-1ms", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.124200Z", "demo"), 0),
            # 2. Forward +500us inside SAME millisecond -> 0
            ("m02-fwd-500us", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.123700Z", "demo"), 0),
            # 3. Forward +1ns inside SAME microsecond -> 0
            ("m02-fwd-1ns", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200000Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.123200001Z", "demo"), 0),
            # 4. Reverse -100us inside SAME millisecond (Stop earlier) -> 1
            ("m02-rev-100us", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.123100Z", "demo"), 1),
            # 5. Reverse -1ns -> 1
            ("m02-rev-1ns", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200001Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.123200000Z", "demo"), 1),
            # 6. Exact nanosecond tie: legacy state.json approval vs canonical mirror Stop -> canonical wins -> 0
            ("m02-tie-canon-stop", make_legacy_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_canonical_ev("case-123", "idle", f"{base_sec}.123200000Z", "demo"), 0),
            # 7. Exact nanosecond tie: canonical state.json approval vs legacy mirror Stop -> canonical wins -> 1
            ("m02-tie-canon-app", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_legacy_ev("case-123", "idle", f"{base_sec}.123200000Z", "demo"), 1),
            # 8. Timezone offset (+08:00) +500us -> Stop wins -> 0
            ("m02-tz-fwd-500us", make_canonical_ev("case-123", "waiting_approval", f"{base_sec}.123200Z", "demo"), make_legacy_ev("case-123", "idle", f"{plus8_sec}.123700+08:00", "demo"), 0),
        ]
        m02_manifest = []
        for cname, st_body, mir_body, want_n in m02_specs:
            d = m_dir / cname
            (d / "sessions").mkdir(parents=True)
            (d / "state.json").write_text(st_body)
            (d / "sessions" / "other.json").write_text(mir_body)
            m02_manifest.append({"name": cname, "dir": str(d), "expectPending": want_n})
        (m_dir / "m02_manifest.json").write_text(json.dumps(m02_manifest))

        # M-03 fixtures: shared Go <-> Swift legacy session_id recoverability vectors
        # Both same-directory Go CLI upgrade AND read-only legacy/sessions Swift upgrade MUST match!
        m03_vectors = [
            ("ascii-32", "a" * 32, True),
            ("ascii-62", "a" * 62, True),
            ("ascii-63", "a" * 63, False),
            ("accent-31", "é" * 31, True),
            ("accent-32", "é" * 32, True),
            ("accent-prefix-30", "abc-" + ("é" * 30), True),
            ("accent-62", "é" * 62, True),
            ("accent-63", "é" * 63, False),
            ("combining-32", "e\u0301" * 32, True),
            ("combining-62", "e\u0301" * 62, True),
            ("combining-63", "e\u0301" * 63, False),
            ("cjk-31", "汉" * 31, True),
            ("cjk-32", "汉" * 32, False),
            ("emoji-31", "😀" * 31, True),
            ("emoji-32", "😀" * 32, False),
            ("emoji-vs16-15", "☀\uFE0F" * 15, True),
            ("emoji-vs16-16", "☀\uFE0F" * 16, False),
            ("zwj-single", "👨‍👩‍👧‍👦", True),
            ("zwj-8", "👨‍👩‍👧‍👦" * 8, False),
        ]
        m03_manifest = []
        for vname, raw_sid, expect_recoverable in m03_vectors:
            # Same-dir upgrade (Go CLI prunes legacy iff recoverable)
            same_d = m_dir / f"m03-same-{vname}"
            (same_d / "sessions").mkdir(parents=True)
            leg_file = same_d / "sessions" / "ABC-001.json"
            leg_file.write_text(make_legacy_ev(raw_sid, "waiting_approval", ts_t1, "demo"))
            run_emit(same_d / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": raw_sid, "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")
            # Go pruning decision MUST equal expect_recoverable!
            assert (not leg_file.exists()) == expect_recoverable, (vname, "Go prune mismatch", leg_file.exists(), expect_recoverable)

            # Read-only legacy/sessions upgrade (Swift deduplicates iff recoverable)
            ro_d = m_dir / f"m03-ro-{vname}"
            (ro_d / "legacy" / "sessions").mkdir(parents=True)
            (ro_d / "legacy" / "sessions" / "ABC-001.json").write_text(make_legacy_ev(raw_sid, "waiting_approval", ts_t1, "demo"))
            run_emit(ro_d / "state.json", "codex", {"hook_event_name": "Stop", "thread_id": raw_sid, "cwd": "/work/demo"}, term_sid="w1t1p1:ABC-001")

            m03_manifest.append({
                "name": vname,
                "sid": raw_sid,
                "expectRecoverable": expect_recoverable,
                "sameDir": str(same_d),
                "roDir": str(ro_d),
            })
        (m_dir / "m03_manifest.json").write_text(json.dumps(m03_manifest))

        print("  PASS: Go CLI J-02/K-02/L-04 (25 cases + 4 trusted), J-03/K-03, J-04/K-04/L-01..L-03, M-02/M-03 (19 vectors) fixtures verified!")

        # N-01 fixtures: 63-cell & 64-cell NFC vs NFD unrecoverable legacy session IDs (codex + generic)
        n01_dir = tmp / "n01_cases"
        n01_dir.mkdir()
        def make_n01_legacy(src: str, sid: str, tsid: str, state: str, ts: str, ws: str) -> str:
            return json.dumps({
                "version": 1, "source": src, "state": state, "session_id": sid,
                "terminal_session_id": tsid, "terminal_tty": "/dev/ttys001",
                "terminal_program": "iTerm.app", "workspace": ws,
                "label": "Bash" if state == "waiting_approval" else "",
                "updated_at": ts,
            }, ensure_ascii=False)
        n01_specs = [
            ("63-codex", "codex", "x" * 62 + "\u00e9", "x" * 62 + "e\u0301"),
            ("64-codex", "codex", "x" * 63 + "\u00e9", "x" * 63 + "e\u0301"),
            ("63-generic", "generic", "x" * 62 + "\u00e9", "x" * 62 + "e\u0301"),
            ("64-generic", "generic", "x" * 63 + "\u00e9", "x" * 63 + "e\u0301"),
        ]
        n01_manifest = []
        for cname, src, sid_a, sid_b in n01_specs:
            # 1. Both A (AA-11) & B (BB-22) pending simultaneously (distinct legacy mirrors)
            d_both = n01_dir / f"{cname}-both"
            (d_both / "sessions").mkdir(parents=True)
            (d_both / "sessions" / "AA-11.json").write_text(make_n01_legacy(src, sid_a, "AA-11", "waiting_approval", ts_t1, "proj-a"), encoding="utf-8")
            (d_both / "sessions" / "BB-22.json").write_text(make_n01_legacy(src, sid_b, "BB-22", "waiting_approval", ts_t2, "proj-b"), encoding="utf-8")
            # 2. A pending -> Stop(A) -> B pending (stale A menu click must produce 0 focuses)
            d_stop_a = n01_dir / f"{cname}-stop-a"
            (d_stop_a / "sessions").mkdir(parents=True)
            (d_stop_a / "sessions" / "AA-11.json").write_text(make_n01_legacy(src, sid_a, "AA-11", "idle", ts_t2, "proj-a"), encoding="utf-8")
            (d_stop_a / "sessions" / "BB-22.json").write_text(make_n01_legacy(src, sid_b, "BB-22", "waiting_approval", ts_t2, "proj-b"), encoding="utf-8")
            # 3. Both pending -> Stop(B) -> A must remain pending (1 remaining: AA-11)
            d_stop_b = n01_dir / f"{cname}-stop-b"
            (d_stop_b / "sessions").mkdir(parents=True)
            (d_stop_b / "sessions" / "AA-11.json").write_text(make_n01_legacy(src, sid_a, "AA-11", "waiting_approval", ts_t1, "proj-a"), encoding="utf-8")
            (d_stop_b / "sessions" / "BB-22.json").write_text(make_n01_legacy(src, sid_b, "BB-22", "idle", ts_t2, "proj-b"), encoding="utf-8")
            n01_manifest.append({
                "name": cname,
                "bothDir": str(d_both),
                "stopADir": str(d_stop_a),
                "stopBDir": str(d_stop_b),
            })
        (n01_dir / "n01_manifest.json").write_text(json.dumps(n01_manifest))

        # ------------------------------------------------------------------
        # Stage B: Swift WindowTracker harness (J-01 cross-queue + J-03 CLI->Swift + I-01/I-02/I-03)
        # ------------------------------------------------------------------
        print("[2/3] Compiling & running Swift WindowTracker harness (J-01 5 rounds + J-03 CLI->Swift)...")
        wt_src = (REPO / "macos/Sources/WindowTracker.swift").read_text()
        wt_patched = re.sub(
            r"private func runIsolatedOSAScript\(_ source: String, timeoutSeconds: Double = 2\.5\) -> \(stdout: String\?, stderr: String, exitCode: Int32, timedOut: Bool\) \{.*?\n\}\n",
            """private func runIsolatedOSAScript(_ source: String, timeoutSeconds: Double = 2.5) -> (stdout: String?, stderr: String, exitCode: Int32, timedOut: Bool) {
    return Capture.shared.invoke(source)
}
""",
            wt_src,
            count=1,
            flags=re.S,
        )
        assert wt_patched != wt_src, "failed to patch runIsolatedOSAScript"
        wt_patched = wt_patched.replace(
            'private func isITermRunning() -> Bool {\n        !NSRunningApplication.runningApplications(withBundleIdentifier: "com.googlecode.iterm2").isEmpty\n    }',
            "private func isITermRunning() -> Bool { true }",
        )
        wt_patched = wt_patched.replace(
            'private func isITermFrontmost() -> Bool {\n        NSWorkspace.shared.frontmostApplication?.bundleIdentifier == "com.googlecode.iterm2"\n    }',
            "private func isITermFrontmost() -> Bool { true }",
        )
        wt_patched = wt_patched.replace(
            "let frontPID = NSWorkspace.shared.frontmostApplication?.processIdentifier\n        guard frontPID == target.ownerPID else { return }",
            "let frontPID: pid_t = target.ownerPID\n        guard frontPID == target.ownerPID else { return }",
        )
        wt_patched = wt_patched.replace("private func synthesizeAgyEvent(", "func synthesizeAgyEvent(")
        wt_patched = wt_patched.replace("private func refreshITermTabsIfRunning()", "func refreshITermTabsIfRunning()")
        wt_patched = wt_patched.replace("private var lastEmittedTarget: AnchorTarget?", "var lastEmittedTarget: AnchorTarget?")
        wt_patched = wt_patched.replace("private(set) var itermStatus: ITermBridgeStatus = .idle", "var itermStatus: ITermBridgeStatus = .idle")
        (tmp / "WindowTracker.swift").write_text(wt_patched)

        tracker_swift = r"""
import AppKit
import Foundation

final class Capture: @unchecked Sendable {
    static let shared = Capture()
    private let lock = NSLock()
    private var scripts: [String] = []
    private var mode = "ok"
    private var arrivedFlag = false
    private var completedCount = 0
    private var resumeSem = DispatchSemaphore(value: 0)
    private var firstHeld = false
    private var firstDenied = false

    func reset(_ m: String = "ok") {
        lock.lock()
        scripts = []
        mode = m
        arrivedFlag = false
        completedCount = 0
        firstHeld = false
        firstDenied = false
        resumeSem = DispatchSemaphore(value: 0)
        lock.unlock()
    }

    func hasArrived() -> Bool {
        lock.lock(); defer { lock.unlock() }
        return arrivedFlag
    }

    func finishedCalls() -> Int {
        lock.lock(); defer { lock.unlock() }
        return completedCount
    }

    func releaseHeld() {
        lock.lock()
        let sem = resumeSem
        lock.unlock()
        sem.signal()
    }

    func logs() -> [String] {
        lock.lock(); defer { lock.unlock() }
        return scripts
    }

    func invoke(_ src: String) -> (String?, String, Int32, Bool) {
        defer {
            lock.lock()
            completedCount += 1
            lock.unlock()
        }
        lock.lock()
        scripts.append(src)
        let m = mode
        let isScan = src.contains("set txt to text of")
        let shouldHold: Bool
        if m == "cross-queue-scan-deny" {
            // Hold ONLY the first selectSession call; let concurrent text scan return -1743 immediately!
            shouldHold = !firstHeld && !isScan
        } else {
            shouldHold = !firstHeld && (m == "hold-deny" || m == "hold-disable" || m == "hold-bounce")
        }
        if shouldHold {
            firstHeld = true
            arrivedFlag = true
        }
        let denyOnce = (m == "deny-first" && !firstDenied)
        if denyOnce { firstDenied = true }
        let res = resumeSem
        lock.unlock()

        if shouldHold {
            _ = res.wait(timeout: .now() + 10)
            if m == "hold-deny" {
                return (nil, "execution error: Not authorized to send Apple events to iTerm2. (-1743)", 1, false)
            }
            return ("OK\n", "", 0, false)
        }
        if m == "cross-queue-scan-deny" && isScan {
            return (nil, "execution error: Not authorized to send Apple events to iTerm2. (-1743)", 1, false)
        }
        if m == "deny-all" || denyOnce {
            return (nil, "execution error: Not authorized to send Apple events to iTerm2. (-1743)", 1, false)
        }
        if m == "missing" {
            return ("NOT_FOUND\n", "", 0, false)
        }
        if src.contains("set sids to") {
            return ("101\tAA-BB\tAA-BB|/dev/ttys001|120|40,\n", "", 0, false)
        }
        if isScan {
            let lines = Array(repeating: "ok", count: 40).joined(separator: "\n")
            return ("AA-BB\t120\t40\n\(lines)", "", 0, false)
        }
        return ("OK\n", "", 0, false)
    }
}

struct J03Entry: Decodable {
    let name: String
    let path: String
    let expectOK: Bool
    let expectUUID: Bool
    let expectTTY: Bool
}

func check(_ cond: Bool, _ msg: String = "", file: StaticString = #fileID, line: UInt = #line) {
    if !cond {
        fputs("FAIL [\(file):\(line)]: \(msg)\n", stderr)
        exit(1)
    }
}

@main struct TrackerRegressions {
    @MainActor static func main() async throws {
        let j03ManifestPath = CommandLine.arguments[1]
        let rec = Capture.shared

        @MainActor func request(_ tr: WindowTracker, _ sid: String?, _ tty: String?) async -> Bool {
            await withCheckedContinuation { cont in
                tr.focusITermSession(uuid: sid, tty: tty) { cont.resume(returning: $0) }
            }
        }
        @MainActor func requestEvent(_ tr: WindowTracker, _ ev: StateEvent) async -> Bool {
            await withCheckedContinuation { cont in
                tr.focusITermSession(for: ev) { cont.resume(returning: $0) }
            }
        }
        @MainActor func seedConnected(_ tr: WindowTracker) {
            tr.itermAutomationEnabled = true
            tr.allowPreviewAnchor = true
            tr.itermStatus = .connected
            tr.lastEmittedTarget = AnchorTarget(
                windowID: 101,
                ownerName: "iTerm2",
                ownerPID: 4242,
                windowFrame: NSRect(x: 0, y: 0, width: 900, height: 600),
                anchorFrame: NSRect(x: 0, y: 0, width: 900, height: 600),
                matchedSession: nil,
                matchedITermUUID: "AA-BB",
                isITerm: true,
                isOccludedAtDefaultCorner: false,
                needsZOrderSync: false
            )
        }

        // 1. Default-off invariant: zero AppleScript calls
        let t0 = WindowTracker()
        let cfg = try JSONDecoder().decode(HexmossConfig.self, from: Data("{}".utf8))
        let mal = try JSONDecoder().decode(HexmossConfig.self, from: Data("{\"iterm_automation\":\"yes\"}".utf8))
        check(!cfg.itermAutomation && !mal.itermAutomation && !t0.itermAutomationEnabled, "default opt-in must be false")
        t0.triggerImmediateTextScan()
        t0.refreshITermTabsIfRunning()
        t0.retryITermAutomation()
        for _ in 0..<8 {
            let ok = await request(t0, "AA-BB", "/dev/ttys001")
            check(!ok, "default disabled focus must be false")
        }
        check(rec.logs().isEmpty, "default disabled must make 0 osascript calls")

        // 2. I-02 Swift title synthesis never populates workspace
        let synth = t0.synthesizeAgyEvent(fromTitle: "◈ agy · /Users/SyntheticUser/Private", sessionUUID: "AA-BB")
        check(synth.workspace == nil && synth.approvalTargetTag(includeTTY: true) == "agy", "synth leaked workspace")

        // 3. J-03 CLI -> JSON -> Swift end-to-end (both focusITermSession(for:) AND 2-arg focusITermSession(uuid:tty:))
        let entries = try JSONDecoder().decode([J03Entry].self, from: Data(contentsOf: URL(fileURLWithPath: j03ManifestPath)))
        let tID = WindowTracker()
        tID.itermAutomationEnabled = true
        for e in entries {
            let ev = try JSONDecoder.hexmossEventDecoder().decode(StateEvent.self, from: Data(contentsOf: URL(fileURLWithPath: e.path)))
            for useEventOverload in [true, false] {
                rec.reset("ok")
                let ok = useEventOverload ? await requestEvent(tID, ev) : await request(tID, ev.terminalSessionID, ev.terminalTTY)
                let logs = rec.logs()
                check(ok == e.expectOK, "J-03 \(e.name) overload=\(useEventOverload) ok=\(ok) want=\(e.expectOK)")
                check(logs.count == (e.expectOK ? 1 : 0), "J-03 \(e.name) overload=\(useEventOverload) calls=\(logs.count)")
                if e.expectUUID {
                    check(logs[0].contains("(unique ID of s) is \"AA-BB\"") && !logs[0].contains("tty of s"), "J-03 uuid script mismatch")
                } else if e.expectTTY {
                    check(logs[0].contains("(tty of s) is \"/dev/ttys001\"") && !logs[0].contains("unique ID of s"), "J-03 tty script mismatch")
                }
            }
        }
        // NOT_FOUND with valid UUID must not fall back to TTY
        rec.reset("missing")
        let missingOK = await request(tID, "AA-BB", "/dev/ttys001")
        check(!missingOK && rec.logs().count == 1 && !rec.logs()[0].contains("tty of s"), "NOT_FOUND fallback")

        // 4. J-01 Cross-queue denial propagation (5 rounds x all 3 first-denial paths + retry + cross-queue race + I-01 hold modes)
        for round in 1...5 {
            // 4a. Each of the 3 entry points (scan, query, select) receiving -1743 FIRST must immediately block ALL 3 queues!
            for firstEntry in ["scan", "query", "select"] {
                let tr = WindowTracker()
                seedConnected(tr)
                rec.reset("deny-first")
                var statusEvents: [ITermBridgeStatus] = []
                tr.onStatusChanged = { statusEvents.append($0) }

                if firstEntry == "scan" {
                    tr.triggerImmediateTextScan()
                } else if firstEntry == "query" {
                    tr.refreshITermTabsIfRunning()
                } else {
                    let ok = await request(tr, "AA-BB", nil)
                    check(!ok, "select deny-first should return false")
                }

                // Wait for denial to propagate to @MainActor
                for _ in 0..<150 {
                    if tr.itermStatus == .denied { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(tr.itermStatus == .denied, "round \(round) \(firstEntry): status=\(tr.itermStatus) calls=\(rec.logs().count)")
                check(statusEvents.contains(.denied), "round \(round) \(firstEntry): onStatusChanged(.denied) missing")
                check(rec.logs().count == 1, "round \(round) \(firstEntry): expected 1 call, got \(rec.logs().count)")

                // Now invoke ALL 3 paths while denied: ZERO new osascript calls allowed!
                tr.triggerImmediateTextScan()
                tr.refreshITermTabsIfRunning()
                let selAfter = await request(tr, "after-denied", nil)
                try await Task.sleep(nanoseconds: 60_000_000)
                check(!selAfter, "round \(round) \(firstEntry): select after denial succeeded")
                check(rec.logs().count == 1, "round \(round) \(firstEntry): cross-queue leak! calls=\(rec.logs().count)")

                // Explicit user retry clears denial and restores execution
                rec.reset("ok")
                tr.retryITermAutomation()
                for _ in 0..<150 {
                    if tr.itermStatus == .connected { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(tr.itermStatus == .connected, "round \(round) \(firstEntry): retry did not reconnect (status=\(tr.itermStatus))")
                let retrySelOK = await request(tr, "AA-BB", nil)
                check(retrySelOK, "round \(round) \(firstEntry): select after retry failed")
            }

            // 4b. Deterministic cross-queue invalidation: selectSession #1 held in-flight and #2 queued on
            //     iterm-bridge; concurrent text scan on text-dodge receives -1743 -> immediately invalidates
            //     #1's stale result AND cancels #2 BEFORE it can enter osascript!
            do {
                let tr = WindowTracker()
                seedConnected(tr)
                rec.reset("cross-queue-scan-deny")
                var completions = [Bool]()
                tr.focusITermSession(uuid: "first", tty: nil) { completions.append($0) }
                for _ in 0..<400 {
                    if rec.hasArrived() { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(rec.hasArrived(), "round \(round) cross-queue-scan-deny first never arrived")
                tr.focusITermSession(uuid: "second", tty: nil) { completions.append($0) }
                tr.triggerImmediateTextScan()
                for _ in 0..<400 {
                    if tr.itermStatus == .denied { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(tr.itermStatus == .denied, "round \(round) cross-queue-scan-deny status=\(tr.itermStatus) calls=\(rec.logs().count) finished=\(rec.finishedCalls())")
                rec.releaseHeld()
                for _ in 0..<400 {
                    if completions.count >= 2 { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                let logs = rec.logs()
                check(completions == [false, false], "round \(round) cross-queue-scan-deny completions=\(completions)")
                check(logs.count == 2 && !logs.contains(where: { $0.contains("\"second\"") }), "round \(round) cross-queue-scan-deny leaked second! calls=\(logs.count)")
                let after = await request(tr, "third", nil)
                check(!after && rec.logs().count == 2, "round \(round) cross-queue-scan-deny third leaked")
            }

            // 4c. Same-queue hold-deny, hold-disable, hold-bounce (I-01 anti-regression)
            for kind in ["hold-deny", "hold-disable", "hold-bounce"] {
                let tr = WindowTracker()
                tr.itermAutomationEnabled = true
                rec.reset(kind)
                var completions = [Bool]()
                tr.focusITermSession(uuid: "first", tty: nil) { completions.append($0) }
                for _ in 0..<400 {
                    if rec.hasArrived() { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(rec.hasArrived(), "round \(round) \(kind) never arrived")
                tr.focusITermSession(uuid: "second", tty: nil) { completions.append($0) }
                if kind == "hold-disable" {
                    tr.itermAutomationEnabled = false
                } else if kind == "hold-bounce" {
                    tr.itermAutomationEnabled = false
                    tr.itermAutomationEnabled = true
                }
                rec.releaseHeld()
                for _ in 0..<400 {
                    if completions.count >= 2 { break }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }
                check(completions == [false, false] && rec.logs().count == 1 && !rec.logs()[0].contains("\"second\""), "round \(round) \(kind) completions=\(completions) calls=\(rec.logs().count)")
                let third = await request(tr, "third", nil)
                check(third == (kind == "hold-bounce"), "round \(round) \(kind) third=\(third)")
                check((tr.itermStatus == .denied) == (kind == "hold-deny"), "round \(round) \(kind) status=\(tr.itermStatus)")
            }

            // 4d. K-01 MainActor stale-delivery window (worker completed & enqueued @MainActor callback,
            //     user disables + re-enables BEFORE @MainActor consumes the stale callback!).
            //     Holding @MainActor synchronously while polling `rec.finishedCalls()` deterministically
            //     guarantees the stale @MainActor Task cannot run until after we toggle off/on!
            func spinUntilWorkerDone(minCalls: Int = 1) {
                let deadline = Date().addingTimeInterval(3.0)
                while rec.finishedCalls() < minCalls && Date() < deadline {
                    usleep(2_000)
                }
                // Give worker 15ms after `invoke` returns to finish post-exec check and enqueue `Task { @MainActor }`
                usleep(15_000)
            }

            // K-01 Case 1: Stale select success must return false after toggle off/on
            do {
                let tr = WindowTracker()
                tr.itermAutomationEnabled = true
                rec.reset("ok")
                var resultVal: Bool? = nil
                tr.focusITermSession(uuid: "AA-BB", tty: nil) { resultVal = $0 }
                spinUntilWorkerDone()
                tr.itermAutomationEnabled = false
                tr.itermAutomationEnabled = true
                for _ in 0..<200 {
                    if resultVal != nil { break }
                    try await Task.sleep(nanoseconds: 5_000_000)
                }
                check(resultVal == false, "K-01 round \(round) stale select success returned \(String(describing: resultVal))")
            }

            // K-01 Case 2: Stale query success must NOT restore .connected after toggle off/on
            do {
                let tr = WindowTracker()
                tr.itermAutomationEnabled = true
                tr.allowPreviewAnchor = true
                rec.reset("ok")
                tr.refreshITermTabsIfRunning()
                spinUntilWorkerDone()
                tr.itermAutomationEnabled = false
                tr.itermAutomationEnabled = true
                try await Task.sleep(nanoseconds: 60_000_000)
                check(tr.itermStatus == .idle, "K-01 round \(round) stale query restored status=\(tr.itermStatus)")
            }

            // K-01 Case 3: Stale scan success must NOT restore cleared terrain after toggle off/on
            do {
                let tr = WindowTracker()
                seedConnected(tr)
                var terrainsAfterToggle = 0
                var armed = false
                tr.onTerrainUpdated = { t in
                    if armed && t != nil { terrainsAfterToggle += 1 }
                }
                rec.reset("ok")
                tr.triggerImmediateTextScan()
                spinUntilWorkerDone()
                tr.itermAutomationEnabled = false
                armed = true
                tr.itermAutomationEnabled = true
                try await Task.sleep(nanoseconds: 60_000_000)
                check(terrainsAfterToggle == 0, "K-01 round \(round) stale scan restored cleared terrain!")
            }

            // K-01 Case 4: Floating mode (isAttachedMode=false) stale select -1743 denial must NOT poison re-enabled generation
            do {
                let tr = WindowTracker()
                tr.isAttachedMode = false
                tr.start()
                tr.itermAutomationEnabled = true
                rec.reset("deny-first")
                var staleResult: Bool? = nil
                tr.focusITermSession(uuid: "AA-BB", tty: nil) { staleResult = $0 }
                spinUntilWorkerDone()
                tr.itermAutomationEnabled = false
                tr.itermAutomationEnabled = true
                for _ in 0..<200 {
                    if staleResult != nil { break }
                    try await Task.sleep(nanoseconds: 5_000_000)
                }
                check(staleResult == false, "K-01 round \(round) stale floating denial returned \(String(describing: staleResult))")
                check(tr.itermStatus == .idle, "K-01 round \(round) stale floating denial poisoned status=\(tr.itermStatus)")
                rec.reset("ok")
                let freshOK = await request(tr, "AA-BB", nil)
                check(freshOK && tr.itermStatus != .denied, "K-01 round \(round) fresh select blocked after stale floating denial")
                tr.stop()
            }
        }
        print("  PASS: Swift WindowTracker J-01 + K-01 (5 rounds x stale-MainActor/cross-queue/retry/race/hold), J-03 (CLI->Swift 8x2), I-02 passed!")
    }
}
"""
        (tmp / "TrackerRegressions.swift").write_text(tracker_swift)
        subprocess.run(
            [
                "swiftc", "-O", "-parse-as-library",
                str(REPO / "macos/Sources/Models.swift"),
                str(REPO / "macos/Sources/ConfigStore.swift"),
                str(REPO / "macos/Sources/TextTerrainEngine.swift"),
                str(tmp / "WindowTracker.swift"),
                str(tmp / "TrackerRegressions.swift"),
                "-o", str(tmp / "tracker-regressions"),
            ],
            check=True,
        )
        subprocess.run([str(tmp / "tracker-regressions"), str(j03_dir / "manifest.json")], check=True)

        # ------------------------------------------------------------------
        # Stage C: Swift StateWatcher + real Menu harness (J-02 UI + J-04 APFS + I-04/I-05/I-06)
        # ------------------------------------------------------------------
        print("[3/3] Compiling & running Swift StateWatcher + Menu harness (J-02 UI, J-04 APFS, I-04..I-06)...")
        sw_src = (REPO / "macos/Sources/StateWatcher.swift").read_text()
        sw_open = sw_src.replace("private struct StateScanSnapshot", "struct StateScanSnapshot").replace(
            "private final class StateScannerEngine", "final class StateScannerEngine"
        )
        (tmp / "StateWatcher.swift").write_text(sw_open)

        main_src = (REPO / "macos/Sources/main.swift").read_text()
        fn_resolved = extract_swift_func(main_src, "private func resolvedLiveSessions(").replace("private func ", "func ")
        fn_live = extract_swift_func(main_src, "private func allLiveApprovalSessions(").replace("private func ", "func ")
        fn_active = extract_swift_func(main_src, "private func activeApprovalTarget(").replace("private func ", "func ")
        fn_urgent = extract_swift_func(main_src, "private func anyLiveUrgentSession(").replace("private func ", "func ")
        fn_click = extract_swift_func(main_src, "@objc private func focusPendingApprovalFromMenu(").replace("@objc private func ", "func ")
        fn_make = extract_swift_func(main_src, "private func makePendingApprovalMenuItem(").replace("private func ", "func ")
        m_block = re.search(r"(let pendingApprovals = allLiveApprovalSessions\(\).*?menu\.addItem\(moreRoot\)\n        \})", main_src, re.S)
        assert m_block, "failed to extract pendingApprovals menu block"
        menu_rows_block = m_block.group(1)

        menu_swift = f"""
import AppKit
import Foundation

struct J04Pair: Decodable {{
    let name: String
    let bothDir: String
    let afterStopDir: String
}}

struct M02Case: Decodable {{
    let name: String
    let dir: String
    let expectPending: Int
}}

struct M03Case: Decodable {{
    let name: String
    let sid: String
    let expectRecoverable: Bool
    let sameDir: String
    let roDir: String
}}

struct N01Case: Decodable {{
    let name: String
    let bothDir: String
    let stopADir: String
    let stopBDir: String
}}

final class ProbeMenu: NSObject {{
    var allLiveSessions = [StateEvent]()
    var activeEvent: StateEvent?
    var fallbackEvent: StateEvent?
    var uiLocale: UILocale = .zh
    var focusedKeys = [String]()
    var focusedTSIDs = [String]()
    var menuRebuilds = 0
    var toasts = [String]()

    func t(_ zh: String, _ en: String) -> String {{ uiLocale == .zh ? zh : en }}
    func menuSymbol(_ name: String) -> NSImage? {{ nil }}
    func focusSession(_ ev: StateEvent) {{
        focusedKeys.append(ev.sessionIdentityKey)
        focusedTSIDs.append(ev.terminalSessionID ?? "")
    }}
    func rebuildStatusMenu() {{ menuRebuilds += 1 }}
    func showToast(_ msg: String, accent: NSColor, duration: TimeInterval) {{ toasts.append(msg) }}

    {fn_resolved}
    {fn_live}
    {fn_active}
    {fn_urgent}
    @objc {fn_click}
    {fn_make}

    func buildApprovalMenu() -> NSMenu {{
        let menu = NSMenu()
        {menu_rows_block}
        return menu
    }}
}}

private final class Sink: @unchecked Sendable {{
    let sem = DispatchSemaphore(value: 0)
    var current: StateScanSnapshot?
    func scan(_ e: StateScannerEngine) -> StateScanSnapshot {{
        e.scheduleScan(forceEmit: false) {{ s in
            self.current = s
            self.sem.signal()
        }}
        precondition(sem.wait(timeout: .now() + 5) == .success)
        return current!
    }}
}}

@main struct MenuAndWatcherRegressions {{
    static func main() throws {{
        let j02ListPath = CommandLine.arguments[1]
        let j04ManifestPath = CommandLine.arguments[2]
        let scratchPath = CommandLine.arguments[3]
        let k03DirPath = CommandLine.arguments[4]
        let k04DirPath = CommandLine.arguments[5]
        let lDirPath = CommandLine.arguments[6]
        let mDirPath = CommandLine.arguments[7]
        let n01DirPath = CommandLine.arguments[8]
        let decoder = JSONDecoder.hexmossEventDecoder()
        let sink = Sink()

        func makeEngine(_ dir: URL) -> StateScannerEngine {{
            StateScannerEngine(
                stateURL: dir.appendingPathComponent("state.json"),
                sessionsDirURL: dir.appendingPathComponent("sessions"),
                profileURL: dir.appendingPathComponent("profile.json"),
                legacySessionsDirURL: dir.appendingPathComponent("legacy/sessions"),
                legacyStateURL: dir.appendingPathComponent("legacy/state.json")
            )
        }}

        // 1. J-02 UI check: CLI-generated legacy Codex approval JSON never displays command/env/path in menu or pill
        let j02Paths = try JSONDecoder().decode([String].self, from: Data(contentsOf: URL(fileURLWithPath: j02ListPath)))
        for p in j02Paths {{
            let ev = try decoder.decode(StateEvent.self, from: Data(contentsOf: URL(fileURLWithPath: p)))
            let menuTitle = ev.approvalMenuTitle(for: .zh)
            let pill = ev.compactApprovalPill(for: .zh, pendingCount: 1)
            precondition(menuTitle == "待审批：Codex · demo", "J-02 unexpected menu title: \\(menuTitle)")
            precondition(pill == "◈ 待审批 · Codex · demo", "J-02 unexpected pill: \\(pill)")
            for bad in ["DEMO_KEY", "OX17", "/Users/Example", "make"] {{
                precondition(!menuTitle.contains(bad) && !pill.contains(bad))
            }}
        }}
        // Defense-in-depth (K-02 / L-04): direct Swift decoding rejects relative paths, tilde, env vars, whitespace, and raw control/BiDi chars
        for badLbl in ["SECRET=1", "./bin/demo", "tools/build", "dev~old", "TEST=DEMO__example", "/Users/Demo/bin/test", "bash -c ok", "make\\ttest", "make\\ntest", "make\\r\\ntest", "bash\\t-c\\tDEMO", "Bash\\n", "\\tBash", " Bash", "Bash ", "\\u{{001B}}[31mBash\\u{{001B}}[0m", "Bash\\u{{202E}}"] {{
            let payload: [String: Any] = ["version": 1, "source": "codex", "state": "waiting_approval", "label": badLbl, "workspace": "demo"]
            let rawBad = try decoder.decode(StateEvent.self, from: try JSONSerialization.data(withJSONObject: payload))
            precondition(rawBad.cleanToolLabel == nil, "K-02/L-04 Swift cleanToolLabel failed to reject \\(badLbl.debugDescription)")
        }}

        // 1b. K-03: invalid-UUID A vs absent-UUID B sharing /dev/ttys001 (no logical session_id)
        let k03Dir = URL(fileURLWithPath: k03DirPath, isDirectory: true)
        let evA = try decoder.decode(StateEvent.self, from: Data(contentsOf: k03Dir.appendingPathComponent("ev-a.json")))
        let evB = try decoder.decode(StateEvent.self, from: Data(contentsOf: k03Dir.appendingPathComponent("ev-b.json")))
        precondition(evA.hasInvalidTerminalSessionID && !evB.hasInvalidTerminalSessionID)
        precondition(evA.sessionIdentityKey != evB.sessionIdentityKey, "K-03 invalid-UUID A and absent-UUID B collided in Swift identity!")
        // Sequence 1: A approval -> Stop(A) -> B approval -> click A's old menu item must NOT select B!
        let k03Probe = ProbeMenu()
        k03Probe.allLiveSessions = [evA]
        let menuWithA = k03Probe.buildApprovalMenu()
        precondition(menuWithA.items.count == 1)
        let rowA = menuWithA.items[0]
        // Now A stops and B starts approval on the same /dev/ttys001
        k03Probe.allLiveSessions = [evB]
        k03Probe.focusPendingApprovalFromMenu(rowA)
        precondition(k03Probe.focusedKeys.isEmpty, "K-03 Seq1 VIOLATION: stale A menu row selected B!")
        precondition(k03Probe.menuRebuilds == 1 && k03Probe.toasts.count == 1)
        // Sequence 2: Both A and B active simultaneously -> both visible and distinct
        k03Probe.allLiveSessions = [evA, evB]
        precondition(k03Probe.allLiveApprovalSessions().count == 2, "K-03 Seq2 expected 2 distinct sessions")

        // 1c. K-04: Pre-v0.8.2 upgrade compatibility (v0.8.1, 15d4c02, read-only legacy dir, truncated 64-char isolation)
        let k04Dir = URL(fileURLWithPath: k04DirPath, isDirectory: true)
        func pendingCount(in sub: String) -> [StateEvent] {{
            let snap = sink.scan(makeEngine(k04Dir.appendingPathComponent(sub, isDirectory: true)))
            let p = ProbeMenu()
            p.allLiveSessions = snap.aliveSessions
            p.fallbackEvent = snap.fallbackEvent
            return p.allLiveApprovalSessions()
        }}
        precondition(pendingCount(in: "v081-repeat").count == 1, "K-04 v0.8.1 + repeat approval must dedup to 1")
        precondition(pendingCount(in: "v081-stop").count == 0, "K-04 v0.8.1 + Stop must clear to 0")
        precondition(pendingCount(in: "15d4-stop").count == 0, "K-04 15d4c02 + Stop must clear to 0")
        precondition(pendingCount(in: "readonly-legacy-stop").count == 0, "K-04 read-only legacy + Stop must dedup to 0 via SHA-256")
        precondition(pendingCount(in: "readonly-legacy-repeat").count == 1, "K-04 read-only legacy + repeat must dedup to 1 via SHA-256")
        let truncPending = pendingCount(in: "truncated-legacy")
        let truncWorkspaces = Set(truncPending.compactMap {{ $0.workspace }})
        precondition(truncPending.count == 3 && truncWorkspaces == Set(["legacy", "new-1", "new-2"]), "K-04 truncated legacy falsely merged new 65-char sessions: \\(truncWorkspaces)")

        // 1d. L-01 / L-02 / L-03 end-to-end Swift scanner + menu + zero-focus verification
        let lDir = URL(fileURLWithPath: lDirPath, isDirectory: true)
        func scanL(_ sub: String) -> (StateScanSnapshot, ProbeMenu) {{
            let snap = sink.scan(makeEngine(lDir.appendingPathComponent(sub, isDirectory: true)))
            let p = ProbeMenu()
            p.allLiveSessions = snap.aliveSessions
            p.fallbackEvent = snap.fallbackEvent
            return (snap, p)
        }}
        // L-01: distinct logical IDs with colliding sanitized display IDs preserve legacy A
        for sub in ["l01-62a-sp-B", "l01-trail-sp", "l01-62a-BBB"] {{
            let (_, p) = scanL(sub)
            let pending = p.allLiveApprovalSessions()
            precondition(pending.count == 1 && pending[0].workspace == "legacy-a", "L-01 \\(sub) expected 1 legacy-a approval, got \\(pending.count)")
        }}
        // L-02: failed canonical mirror write preserves legacy A; adding B yields 2 pending approvals
        for sub in ["l02-v081-fail", "l02-15d4-fail"] {{
            let (_, p) = scanL(sub)
            let pending = p.allLiveApprovalSessions()
            let wsSet = Set(pending.compactMap {{ $0.workspace }})
            precondition(pending.count == 2 && wsSet == Set(["legacy-a", "proj-b"]), "L-02 \\(sub) expected 2 approvals (legacy-a, proj-b), got \\(wsSet)")
        }}
        // L-03: primary state.json fallback MUST NOT resurrect cleared approvals; clicking stale menu row -> 0 focuses
        let preStopEv = try decoder.decode(StateEvent.self, from: Data(contentsOf: lDir.appendingPathComponent("pre-stop-approval.json")))
        let legAppEv = try decoder.decode(StateEvent.self, from: Data(contentsOf: lDir.appendingPathComponent("legacy-approval.json")))
        let canonStopEv = try decoder.decode(StateEvent.self, from: Data(contentsOf: lDir.appendingPathComponent("canonical-stop.json")))
        let staleMenuOwner = ProbeMenu()
        staleMenuOwner.allLiveSessions = [preStopEv]
        let staleRow = staleMenuOwner.buildApprovalMenu().items[0]
        for sub in ["l03-old-app-new-stop", "l03-new-app-legacy-stop-same", "l03-new-app-legacy-stop-dir", "l03-same-ts-legacy-state-new-stop"] {{
            let (snap, p) = scanL(sub)
            precondition(p.allLiveApprovalSessions().isEmpty, "L-03 \\(sub) resurrected approval! alive=\\(snap.aliveSessions) fb=\\(String(describing: snap.fallbackEvent))")
            precondition(p.activeApprovalTarget() == nil && p.anyLiveUrgentSession() == nil, "L-03 \\(sub) urgent target leaked")
            p.focusPendingApprovalFromMenu(staleRow)
            precondition(p.focusedKeys.isEmpty, "L-03 \\(sub) stale menu click triggered focus!")
        }}
        // L-03 direct ProbeMenu bypass (without scanner): stale legacy fallback + stale activeEvent must NOT resurrect canonical Stop
        let directL03 = ProbeMenu()
        directL03.allLiveSessions = [canonStopEv]
        directL03.fallbackEvent = legAppEv
        directL03.activeEvent = legAppEv
        precondition(directL03.allLiveApprovalSessions().isEmpty, "L-03 direct bypass resurrected approval")
        precondition(directL03.activeApprovalTarget() == nil && directL03.anyLiveUrgentSession() == nil, "L-03 direct bypass leaked active/urgent")
        directL03.focusPendingApprovalFromMenu(staleRow)
        precondition(directL03.focusedKeys.isEmpty, "L-03 direct bypass stale click triggered focus!")

        // 1e. M-01: Real short-lived child process alive -> exited across consecutive scans (all 4 legacy/canonical pairs + state.json fallback)
        let mDir = URL(fileURLWithPath: mDirPath, isDirectory: true)
        let m01Base = mDir.appendingPathComponent("m01", isDirectory: true)
        try FileManager.default.createDirectory(at: m01Base, withIntermediateDirectories: true)
        let m01CanonKey = StateEvent.canonicalLogicalSessionKey(normalizedSource: "codex", sessionID: "m01-case")
        let m01CanonFile = m01CanonKey.replacingOccurrences(of: ":", with: "_") + ".json"
        let isoM01 = ISO8601DateFormatter()
        isoM01.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let m01T1 = isoM01.string(from: Date().addingTimeInterval(-12))
        let m01T2 = isoM01.string(from: Date().addingTimeInterval(-4))
        func writeJSON(_ obj: [String: Any], to url: URL) throws {{
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            let data = try JSONSerialization.data(withJSONObject: obj)
            try data.write(to: url, options: .atomic)
        }}
        func m01Payload(state: String, canonical: Bool, ts: String, hostPID: Int32?) -> [String: Any] {{
            var d: [String: Any] = [
                "version": 1, "source": "codex", "state": state, "session_id": "m01-case",
                "terminal_session_id": "ABC-001", "terminal_tty": "/dev/ttys001",
                "terminal_program": "iTerm.app", "workspace": "demo",
                "label": state == "waiting_approval" ? "Bash" : "",
                "updated_at": ts
            ]
            if canonical {{ d["session_key"] = m01CanonKey }}
            if let pid = hostPID {{ d["host_pid"] = Int(pid) }}
            return d
        }}
        let m01Pairs: [(String, Bool, String, Bool, String, Bool)] = [
            // (name, appCanonical, appFile, stopCanonical, stopFile, keepStaleAppInStateJSON)
            ("v081-app-to-canon-stop", false, "ABC-001.json", true, m01CanonFile, false),
            ("canon-app-to-v081-stop", true, m01CanonFile, false, "ABC-001.json", false),
            ("15d4-app-to-canon-stop", false, "codex__m01-case.json", true, m01CanonFile, false),
            ("canon-app-to-15d4-stop", true, m01CanonFile, false, "codex__m01-case.json", false),
            ("stale-state-json-with-dead-stop", true, m01CanonFile, false, "ABC-001.json", true),
        ]
        for (cname, appCanon, appFile, stopCanon, stopFile, keepStaleState) in m01Pairs {{
            let dir = m01Base.appendingPathComponent(cname, isDirectory: true)
            let engine = makeEngine(dir)
            let appObj = m01Payload(state: "waiting_approval", canonical: appCanon, ts: m01T1, hostPID: nil)
            try writeJSON(appObj, to: dir.appendingPathComponent("sessions").appendingPathComponent(appFile))
            try writeJSON(appObj, to: dir.appendingPathComponent("state.json"))

            // Phase 1: Approval active -> 1 pending, capture menu item
            let snap1 = sink.scan(engine)
            let p1 = ProbeMenu()
            p1.allLiveSessions = snap1.aliveSessions
            p1.fallbackEvent = snap1.fallbackEvent
            precondition(p1.allLiveApprovalSessions().count == 1, "M-01 \\(cname) phase 1 expected 1 approval")
            let staleM01Row = p1.buildApprovalMenu().items[0]

            // Spawn a real controlled short-lived child process for the newer Stop event
            let child = Process()
            child.executableURL = URL(fileURLWithPath: "/bin/sleep")
            child.arguments = ["30"]
            try child.run()
            let childPID = child.processIdentifier
            let stopObj = m01Payload(state: "idle", canonical: stopCanon, ts: m01T2, hostPID: childPID)
            try writeJSON(stopObj, to: dir.appendingPathComponent("sessions").appendingPathComponent(stopFile))
            if !keepStaleState {{
                try writeJSON(stopObj, to: dir.appendingPathComponent("state.json"))
            }}

            // Phase 2: Newer Stop with child process ALIVE -> 0 pending, 0 focus
            let snap2 = sink.scan(engine)
            let p2 = ProbeMenu()
            p2.allLiveSessions = snap2.aliveSessions
            p2.fallbackEvent = snap2.fallbackEvent
            precondition(p2.allLiveApprovalSessions().isEmpty, "M-01 \\(cname) phase 2 expected 0 approvals")
            p2.focusPendingApprovalFromMenu(staleM01Row)
            precondition(p2.focusedKeys.isEmpty, "M-01 \\(cname) phase 2 stale click focused!")

            // Terminate child process and wait for exit so kill(pid, 0) fails with ESRCH
            child.terminate()
            child.waitUntilExit()
            precondition(kill(childPID, 0) != 0, "M-01 \\(cname) child PID still alive after waitUntilExit")

            // Phase 3: Consecutive scan on SAME engine AFTER Stop host exits -> older approval MUST stay suppressed!
            let snap3 = sink.scan(engine)
            let p3 = ProbeMenu()
            p3.allLiveSessions = snap3.aliveSessions
            p3.fallbackEvent = snap3.fallbackEvent
            precondition(p3.allLiveApprovalSessions().isEmpty, "M-01 \\(cname) phase 3 RESURRECTED approval after Stop host exited! alive=\\(snap3.aliveSessions) fb=\\(String(describing: snap3.fallbackEvent))")
            precondition(p3.activeApprovalTarget() == nil && p3.anyLiveUrgentSession() == nil, "M-01 \\(cname) phase 3 leaked urgent/active target")
            p3.focusPendingApprovalFromMenu(staleM01Row)
            precondition(p3.focusedKeys.isEmpty, "M-01 \\(cname) phase 3 stale menu click triggered focus after Stop host exited!")
        }}

        // 1f. M-02: Sub-millisecond (microsecond & nanosecond) + exact tie + timezone offset ordering
        let m02Cases = try JSONDecoder().decode([M02Case].self, from: Data(contentsOf: mDir.appendingPathComponent("m02_manifest.json")))
        for mc in m02Cases {{
            let snap = sink.scan(makeEngine(URL(fileURLWithPath: mc.dir, isDirectory: true)))
            let p = ProbeMenu()
            p.allLiveSessions = snap.aliveSessions
            p.fallbackEvent = snap.fallbackEvent
            let pending = p.allLiveApprovalSessions()
            precondition(pending.count == mc.expectPending, "M-02 \\(mc.name) expected \\(mc.expectPending) pending, got \\(pending.count)")
            if mc.expectPending == 0 {{
                p.focusPendingApprovalFromMenu(staleRow)
                precondition(p.focusedKeys.isEmpty, "M-02 \\(mc.name) stale click triggered focus!")
            }}
        }}

        // 1g. M-03: Shared Go <-> Swift legacy session_id recoverability vectors (19 vectors x both same-dir & read-only legacy)
        let m03Cases = try JSONDecoder().decode([M03Case].self, from: Data(contentsOf: mDir.appendingPathComponent("m03_manifest.json")))
        for mc in m03Cases {{
            let swiftRec = StateEvent.isRecoverableLegacySessionID(mc.sid)
            precondition(swiftRec == mc.expectRecoverable, "M-03 \\(mc.name) Swift isRecoverable=\\(swiftRec) != expected \\(mc.expectRecoverable)")
            let wantPending = mc.expectRecoverable ? 0 : 1
            for (kind, dirPath) in [("same-dir", mc.sameDir), ("ro-legacy", mc.roDir)] {{
                let snap = sink.scan(makeEngine(URL(fileURLWithPath: dirPath, isDirectory: true)))
                let p = ProbeMenu()
                p.allLiveSessions = snap.aliveSessions
                p.fallbackEvent = snap.fallbackEvent
                let got = p.allLiveApprovalSessions().count
                precondition(got == wantPending, "M-03 \\(mc.name) [\\(kind)] expected \\(wantPending) pending, got \\(got)")
            }}
        }}

        // 1h. N-01: 63-cell & 64-cell NFC vs NFD unrecoverable legacy session IDs must NEVER collide via Swift Unicode equivalence
        let n01Dir = URL(fileURLWithPath: n01DirPath, isDirectory: true)
        let n01Cases = try JSONDecoder().decode([N01Case].self, from: Data(contentsOf: n01Dir.appendingPathComponent("n01_manifest.json")))
        for nc in n01Cases {{
            // Scenario 1 & 2: Both A (AA-11, proj-a) & B (BB-22, proj-b) pending -> 2 distinct approvals, clicking A focuses AA-11, clicking B focuses BB-22
            let snapBoth = sink.scan(makeEngine(URL(fileURLWithPath: nc.bothDir, isDirectory: true)))
            let pBoth = ProbeMenu()
            pBoth.allLiveSessions = snapBoth.aliveSessions
            pBoth.fallbackEvent = snapBoth.fallbackEvent
            let pendingBoth = pBoth.allLiveApprovalSessions()
            precondition(pendingBoth.count == 2, "N-01 \\(nc.name) both pending expected 2, got \\(pendingBoth.count)")
            precondition(pendingBoth[0].sessionIdentityKey != pendingBoth[1].sessionIdentityKey, "N-01 \\(nc.name) NFC/NFD keys collided!")
            let menuBoth = pBoth.buildApprovalMenu()
            precondition(menuBoth.items.count == 2, "N-01 \\(nc.name) expected 2 menu rows")
            let rowA = menuBoth.items.first(where: {{ $0.title.contains("proj-a") }})!
            let rowB = menuBoth.items.first(where: {{ $0.title.contains("proj-b") }})!
            pBoth.focusPendingApprovalFromMenu(rowA)
            pBoth.focusPendingApprovalFromMenu(rowB)
            precondition(pBoth.focusedTSIDs == ["AA-11", "BB-22"], "N-01 \\(nc.name) click targets wrong: \\(pBoth.focusedTSIDs)")

            // Scenario 3: A stopped, B still pending -> clicking A's stale menu row MUST trigger 0 focuses (never jump to BB-22!)
            let snapStopA = sink.scan(makeEngine(URL(fileURLWithPath: nc.stopADir, isDirectory: true)))
            let pStopA = ProbeMenu()
            pStopA.allLiveSessions = snapStopA.aliveSessions
            pStopA.fallbackEvent = snapStopA.fallbackEvent
            let pendingAfterA = pStopA.allLiveApprovalSessions()
            precondition(pendingAfterA.count == 1 && pendingAfterA[0].terminalSessionID == "BB-22", "N-01 \\(nc.name) after Stop(A) expected only BB-22")
            pStopA.focusPendingApprovalFromMenu(rowA)
            precondition(pStopA.focusedTSIDs.isEmpty, "N-01 \\(nc.name) stale A row falsely focused \\(pStopA.focusedTSIDs)!")

            // Scenario 4: B stopped -> A (AA-11) MUST remain pending!
            let snapStopB = sink.scan(makeEngine(URL(fileURLWithPath: nc.stopBDir, isDirectory: true)))
            let pStopB = ProbeMenu()
            pStopB.allLiveSessions = snapStopB.aliveSessions
            pStopB.fallbackEvent = snapStopB.fallbackEvent
            let pendingAfterB = pStopB.allLiveApprovalSessions()
            precondition(pendingAfterB.count == 1 && pendingAfterB[0].terminalSessionID == "AA-11", "N-01 \\(nc.name) after Stop(B) expected AA-11 preserved, got \\(pendingAfterB.count)")
        }}

        // 2. J-04 End-to-End CLI -> APFS -> Swift scanner, menu, badge & stale click
        let j04Pairs = try JSONDecoder().decode([J04Pair].self, from: Data(contentsOf: URL(fileURLWithPath: j04ManifestPath)))
        for pair in j04Pairs {{
            let bothSnap = sink.scan(makeEngine(URL(fileURLWithPath: pair.bothDir, isDirectory: true)))
            let probe = ProbeMenu()
            probe.allLiveSessions = bothSnap.aliveSessions
            probe.fallbackEvent = bothSnap.fallbackEvent
            let pendingBoth = probe.allLiveApprovalSessions()
            precondition(pendingBoth.count == 2, "J-04 \\(pair.name): expected 2 pending approvals in Swift, got \\(pendingBoth.count)")
            let menuBoth = probe.buildApprovalMenu()
            precondition(menuBoth.items.count == 2)
            let pillBoth = probe.activeApprovalTarget()!.compactApprovalPill(for: .zh, pendingCount: pendingBoth.count)
            precondition(pillBoth.hasPrefix("◈ 2待审批 · Codex · "), "J-04 \\(pair.name): unexpected pill \\(pillBoth)")

            // Click each of the 2 rows -> focuses distinct keys
            probe.focusPendingApprovalFromMenu(menuBoth.items[0])
            probe.focusPendingApprovalFromMenu(menuBoth.items[1])
            precondition(probe.focusedKeys.count == 2 && probe.focusedKeys[0] != probe.focusedKeys[1])

            // After Stop(A): ONLY B remains waiting_approval in Swift!
            let stopSnap = sink.scan(makeEngine(URL(fileURLWithPath: pair.afterStopDir, isDirectory: true)))
            probe.allLiveSessions = stopSnap.aliveSessions
            probe.fallbackEvent = stopSnap.fallbackEvent
            let pendingAfter = probe.allLiveApprovalSessions()
            precondition(pendingAfter.count == 1 && pendingAfter[0].workspace == "proj-b", "J-04 \\(pair.name): after Stop(A) expected only proj-b, got \\(pendingAfter)")

            // Clicking the now-expired proj-a menu item must NOT jump to proj-b (I-04)
            let projARow = menuBoth.items.first(where: {{ $0.title.contains("proj-a") }})!
            let beforeClicks = probe.focusedKeys.count
            probe.focusPendingApprovalFromMenu(projARow)
            precondition(probe.focusedKeys.count == beforeClicks, "J-04/I-04 \\(pair.name): expired row jumped to proj-b!")
        }}

        // 3. I-05 (7/7 reachable via overflow submenu) + I-06 (source/sessionKey/terminalProgram/expiry + zero heartbeat churn)
        let base = URL(fileURLWithPath: scratchPath, isDirectory: true)
        let fm = FileManager.default
        let sdir = base.appendingPathComponent("sessions")
        try fm.createDirectory(at: sdir, withIntermediateDirectories: true)
        let fb = base.appendingPathComponent("state.json")
        let t = Date()
        let iso = ISO8601DateFormatter()
        func makeEv(n: Int, src: String = "codex", ws: String = "lab", sid: String = "", sk: String? = nil, prog: String = "iTerm.app", state: String = "waiting_approval", sec: Double = 0) throws -> Data {{
            var raw: [String: Any] = [
                "version": 1, "source": src, "state": state,
                "session_id": sid.isEmpty ? "proj-\\(n)" : sid,
                "terminal_session_id": "TT\\(n)", "terminal_tty": "/dev/ttys00\\(n)",
                "workspace": ws, "terminal_program": prog, "label": "Bash",
                "updated_at": iso.string(from: t.addingTimeInterval(sec == 0 ? -Double(n) : sec))
            ]
            if let sk {{ raw["session_key"] = sk }}
            return try JSONSerialization.data(withJSONObject: raw)
        }}
        for i in 1...7 {{
            try makeEv(n: i).write(to: sdir.appendingPathComponent("ev-\\(i).json"))
        }}
        try makeEv(n: 8, src: "claude", sid: "expired", sec: -400).write(to: sdir.appendingPathComponent("ev-8.json"))
        try makeEv(n: 1).write(to: fb)

        let snap = sink.scan(makeEngine(base))
        let probe7 = ProbeMenu()
        probe7.allLiveSessions = snap.aliveSessions
        probe7.fallbackEvent = snap.fallbackEvent
        let m7 = probe7.buildApprovalMenu()
        precondition(m7.items.count == 6 && m7.items[5].submenu?.items.count == 2)

        // I-06 signature & heartbeat coalescing
        let sep = base.appendingPathComponent("sep")
        try fm.createDirectory(at: sep, withIntermediateDirectories: true)
        let eSep = makeEngine(sep)
        func scanSep(_ data: Data) throws -> StateScanSnapshot {{
            try data.write(to: sep.appendingPathComponent("state.json"), options: .atomic)
            return sink.scan(eSep)
        }}
        let s1 = try scanSep(makeEv(n: 9, src: "codex", sid: "same64", sk: "lsid:codex:00000000000000000000000000000001", sec: -260))
        let s2 = try scanSep(makeEv(n: 9, src: "codex", sid: "same64", sk: "lsid:codex:00000000000000000000000000000002", sec: -260))
        let s3 = try scanSep(makeEv(n: 9, src: "claude", sid: "same64", sk: "lsid:claude:00000000000000000000000000000002", sec: -260))
        let s4 = try scanSep(makeEv(n: 9, src: "claude", sid: "same64", sk: "lsid:claude:00000000000000000000000000000002", prog: "ghostty", sec: -260))
        let s5 = try scanSep(makeEv(n: 9, src: "claude", sid: "same64", sk: "lsid:claude:00000000000000000000000000000002", prog: "ghostty", sec: -2))
        precondition(s1.signature != s2.signature, "session_key change must change signature")
        precondition(s2.signature != s3.signature, "source change must change signature")
        precondition(s3.signature != s4.signature, "terminalProgram change must change signature")
        precondition(s4.signature != s5.signature, "approval expiry refresh must change signature")

        let bucketBase = floor(t.timeIntervalSince1970 / 15.0) * 15.0 + 2.0
        let w1 = try scanSep(makeEv(n: 10, state: "working", sec: bucketBase - t.timeIntervalSince1970))
        let w2 = try scanSep(makeEv(n: 10, state: "working", sec: (bucketBase + 3.0) - t.timeIntervalSince1970))
        precondition(w1.signature == w2.signature && w2.modelDidChange)
        let w3 = sink.scan(eSep)
        precondition(w2.signature == w3.signature && !w3.modelDidChange)

        print("  PASS: Swift Menu + StateWatcher J-02/K-02/L-04 UI, J-04/K-03/K-04/L-01..L-03, M-01 (5x real child exit), M-02 (8x sub-ms/ns/tz), M-03 (19x2 Go<->Swift), N-01 (4x NFC/NFD 63-64), I-04..I-06 passed!")
    }}
}}
"""
        (tmp / "MenuAndWatcherRegressions.swift").write_text(menu_swift)
        subprocess.run(
            [
                "swiftc", "-O", "-parse-as-library",
                str(REPO / "macos/Sources/Models.swift"),
                str(tmp / "StateWatcher.swift"),
                str(tmp / "MenuAndWatcherRegressions.swift"),
                "-o", str(tmp / "menu-watcher-regressions"),
            ],
            check=True,
        )
        j02_list_path = j02_dir / "files.json"
        j02_list_path.write_text(json.dumps(j02_files))
        scratch = tmp / "scratch"
        scratch.mkdir()
        subprocess.run(
            [str(tmp / "menu-watcher-regressions"), str(j02_list_path), str(j04_dir / "manifest.json"), str(scratch), str(k03_dir), str(k04_dir), str(l_dir), str(m_dir), str(n01_dir)],
            check=True,
        )
        print("ALL macOS Go-CLI <-> Swift regressions (N-01, M-01..M-03, L-01..L-04, K-01..K-04, J-01..J-04 & I-01..I-07) PASSED!")
        return 0
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
