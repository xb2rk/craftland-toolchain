#!/usr/bin/env python3
"""Phase 11.2 join: correlate dedupe log, trial timing JSONL, editorGen
watch log and wrapper telemetry by timestamp windows.

Inputs (all in %TEMP% unless noted):
  fc-compile-dedupe.log        (asar-v2 compile-dedupe runtime)
  fc11-observatory.jsonl       (trial-editorgen-timing spec)
  fc11-editorgen-watch.jsonl   (scripts/p11-editorgen-watch.ps1)
  <LOCALAPPDATA>/craftland-toolchain/cache/fcwrap-telemetry.jsonl

For every dedupe "spawn" line it prints the regen timings, trial
per-generator breakdown and editorGen file changes inside a +-3s window,
plus wrapper telemetry rows whose traceId matches the spawn key when
present (dedupe keys are 12-char prefixes; telemetry traceId is the
publish-route trace, matched by time window only).

Usage: python scripts/p11-join-observatory.py [--since ISO8601]
"""
import argparse
import json
import os
import re
import sys
from datetime import datetime, timedelta

TEMP = os.environ.get("TEMP", "")
LOCAL = os.environ.get("LOCALAPPDATA", "")


def parse_ts(s):
    try:
        return datetime.fromisoformat(s.replace("Z", "+00:00")).replace(tzinfo=None)
    except Exception:
        return None


def load_jsonl(path):
    rows = []
    if not os.path.exists(path):
        return rows
    for line in open(path, encoding="utf-8", errors="replace"):
        line = line.strip()
        if not line:
            continue
        try:
            rows.append(json.loads(line))
        except Exception:
            pass
    return rows


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--since", default="", help="only spawns at/after this ISO timestamp")
    args = ap.parse_args()
    since = parse_ts(args.since) if args.since else None

    dedupe_path = os.path.join(TEMP, "fc-compile-dedupe.log")
    spawns = []
    regens = []  # (ts, ms, failed)
    if os.path.exists(dedupe_path):
        for line in open(dedupe_path, encoding="utf-8", errors="replace"):
            parts = line.strip().split(" ", 1)
            if len(parts) < 2:
                continue
            ts = parse_ts(parts[0])
            msg = parts[1]
            m = re.search(r"GenerateEditorLib took (\d+)ms( FAILED)?", msg)
            if m and ts:
                regens.append((ts, int(m.group(1)), bool(m.group(2))))
            if msg.startswith("spawn ") and ts:
                spawns.append((ts, msg))

    trial = load_jsonl(os.path.join(TEMP, "fc11-observatory.jsonl"))
    for r in trial:
        r["_dt"] = parse_ts(r.get("ts", ""))
    watch = load_jsonl(os.path.join(TEMP, "fc11-editorgen-watch.jsonl"))
    for r in watch:
        r["_dt"] = parse_ts(r.get("ts", ""))
    telemetry = load_jsonl(os.path.join(LOCAL, "craftland-toolchain", "cache", "fcwrap-telemetry.jsonl"))
    for r in telemetry:
        r["_dt"] = parse_ts(r.get("time", ""))

    def window(rows, center, secs=3):
        lo, hi = center - timedelta(seconds=secs), center + timedelta(seconds=secs)
        return [r for r in rows if r.get("_dt") and lo <= r["_dt"] <= hi]

    n = 0
    for ts, msg in spawns:
        if since and ts < since:
            continue
        n += 1
        print(f"\n=== spawn @{ts.isoformat()} :: {msg}")
        near_regens = [(t, ms, f) for (t, ms, f) in regens if abs((t - ts).total_seconds()) <= 3]
        for t, ms, f in sorted(near_regens):
            print(f"  regen {t.isoformat()} {ms}ms failed={f}")
        trial_rows = window(trial, ts)
        if trial_rows:
            totals = {}
            for r in trial_rows:
                key = (r.get("phase"), r.get("name"), r.get("scope", ""))
                totals[key] = totals.get(key, 0.0) + float(r.get("ms", 0))
            print("  trial per-generator (summed in window):")
            for (phase, name, scope), ms in sorted(totals.items(), key=lambda kv: -kv[1])[:12]:
                print(f"    {phase}/{name} scope={scope!r} {ms:.1f}ms")
        else:
            print("  trial: (none in window - trial spec not installed/active?)")
        w_rows = window(watch, ts)
        if w_rows:
            print(f"  editorGen watch: {len(w_rows)} change record(s) in window")
        telem = window(telemetry, ts)
        for r in telem:
            print(f"  wrapper telemetry: status={r.get('status')} kind={r.get('kind')} purpose={r.get('purpose')} trace={r.get('traceId')} editor={str(r.get('editorDigest') or '')[:12]} cache={r.get('cache')} sources={r.get('sources')} diagErrors={r.get('diagErrors')} emitMs={r.get('emitMs')}")
    print(f"\nspawns shown: {n} (regen total in log: {len(regens)}, trial rows: {len(trial)}, watch rows: {len(watch)}, telemetry rows: {len(telemetry)})")


if __name__ == "__main__":
    sys.exit(main())
