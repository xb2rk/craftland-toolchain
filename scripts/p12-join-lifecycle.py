#!/usr/bin/env python3
"""Phase 12.0 join: one timeline from lifecycle probe JSONL,
compile-dedupe log and wrapper telemetry.

Sources (all in %TEMP% unless noted):
  fc12-lifecycle.jsonl   (trial-lifecycle-timing spec)
  fc-compile-dedupe.log  (asar-v2 compile-dedupe runtime)
  <LOCALAPPDATA>/craftland-toolchain/cache/fcwrap-telemetry.jsonl

Lines are merged and sorted by wall-clock timestamp; durations from
WrapSpan/WrapTransaction probes and dedupe spawn lines ride along,
so a cold launch reads: main entry-init -> index entry-init ->
project-load-start -> spawns -> project-load-end ->
project-loaded-event -> onbuild-start -> span:exportFCG ->
spawn (compiler) -> tx:build -> rungame-window -> gameview
entry-init -> unity-env-ready -> bus-loadproject-loop.

Usage: python scripts/p12-join-lifecycle.py [--since ISO8601]
"""
import argparse
import json
import os
import sys
from datetime import datetime, timedelta

TEMP = os.environ.get("TEMP", "")
LOCAL = os.environ.get("LOCALAPPDATA", "")


def parse_ts(s):
    try:
        return datetime.fromisoformat(s.replace("Z", "+00:00")).replace(tzinfo=None)
    except Exception:
        return None


def short_entry(href):
    h = (href or "").lower()
    for key in ("editorview", "gameview", "debugview", "index"):
        if key in h:
            return key
    return "main" if h == "main" else href


def load_lifecycle(path):
    rows = []
    if not os.path.exists(path):
        return rows
    for line in open(path, encoding="utf-8", errors="replace"):
        line = line.strip()
        if not line:
            continue
        try:
            r = json.loads(line)
        except Exception:
            continue
        dt = parse_ts(r.get("ts", ""))
        if dt:
            rows.append((dt, "LC", f"{short_entry(r.get('entry'))} {r.get('name')} ms={r.get('ms')} {r.get('status') or ''}".rstrip()))
    return rows


def load_dedupe(path):
    rows = []
    if not os.path.exists(path):
        return rows
    for line in open(path, encoding="utf-8", errors="replace"):
        line = line.strip()
        if not line:
            continue
        ts, _, rest = line.partition(" ")
        dt = parse_ts(ts)
        if dt and (rest.startswith("spawn ") or rest.startswith("bypass ") or rest.startswith("GenerateEditorLib")):
            rows.append((dt, "DD", rest))
    return rows


def load_telemetry(path):
    rows = []
    if not os.path.exists(path):
        return rows
    for line in open(path, encoding="utf-8", errors="replace"):
        line = line.strip()
        if not line:
            continue
        try:
            r = json.loads(line)
        except Exception:
            continue
        # Keep rows that carry pairing fields or a real compile outcome.
        if not (r.get("kind") or r.get("status") in ("ok", "stock-fallback")):
            continue
        dt = parse_ts(r.get("time", ""))
        if dt:
            rows.append((dt, "TEL", f"status={r.get('status')} kind={r.get('kind')} purpose={r.get('purpose')} cache={r.get('cache')} emitMs={r.get('emitMs')} diag={r.get('diagErrors')} proj={r.get('project')} trace={str(r.get('traceId') or '')[:18]}"))
    return rows


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--since", default="", help="only events at/after this ISO timestamp (local or UTC)")
    ap.add_argument("--local", action="store_true", help="print times shifted +7h (local) instead of UTC")
    args = ap.parse_args()
    since = parse_ts(args.since) if args.since else None

    events = []
    events += load_lifecycle(os.path.join(TEMP, "fc12-lifecycle.jsonl"))
    events += load_dedupe(os.path.join(TEMP, "fc-compile-dedupe.log"))
    events += load_telemetry(os.path.join(LOCAL, "craftland-toolchain", "cache", "fcwrap-telemetry.jsonl"))
    # Mid-session cache churn (2026-12-30) moved the live cache root
    # aside to cache_failed; include it so no pairing rows are lost.
    events += load_telemetry(os.path.join(LOCAL, "craftland-toolchain", "cache_failed", "fcwrap-telemetry.jsonl"))
    events.sort(key=lambda e: e[0])

    shown = 0
    for dt, src, text in events:
        if since and dt < since:
            continue
        shown_dt = dt + timedelta(hours=7) if args.local else dt
        print(f"{shown_dt.strftime('%H:%M:%S.%f')[:-3]} {src:<3} {text}")
        shown += 1
    print(f"\nevents shown: {shown} (lifecycle + dedupe spawn/regen + telemetry with pairing fields)")
    print("tip: pass --since <session-start-utc> to window one launch; --local prints +07 times")
    return 0


if __name__ == "__main__":
    sys.exit(main())
