"use strict";
// read-probe: measurement module (dormant unless enabled).
//
//   - ACTIVE only when a sentinel file `read-probe.enabled` exists
//     either in the _patchmods root or its modules/ subdir. Otherwise
//     it installs nothing and returns immediately.
//   - When active: counts fs.readFileSync / fs.existsSync calls by
//     directory prefix and total bytes read, and every 10s appends one
//     JSON line to <os.tmpdir()>/fc-read-probe.jsonl. Wrappers are
//     pure pass-through counters and never alter behavior.
//   - Also reports freeze-guard stats when that module installed first
//     (fs.existsSync.__patchmodFreezeGuard).
//
// Remove the sentinel (or the module entry) when done measuring.
function readProbe(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("read-probe"))
        return;
    const fs = api.fs || require("fs");
    const path = api.path || require("path");
    const os = require("os");
    if (!fs || typeof fs.existsSync !== "function")
        return;
    try {
        const dir = (api.modulesDir || "") + "";
        if (!dir)
            return;
        const enabled = fs.existsSync(path.join(dir, "read-probe.enabled")) ||
            fs.existsSync(path.join(dir, "modules", "read-probe.enabled"));
        if (!enabled)
            return;
    }
    catch (_) {
        return;
    }
    if (fs.readFileSync && fs.readFileSync.__patchmodReadProbe) {
        if (typeof api.mark === "function")
            api.mark("read-probe");
        return;
    }
    const outPath = path.join(os.tmpdir(), "fc-read-probe.jsonl");
    const FLUSH_MS = 10000;
    const counts = new Map();
    let totalReads = 0;
    let totalExists = 0;
    function prefixOf(p) {
        if (typeof p !== "string")
            return "<non-string>";
        const norm = p.replace(/\\/g, "/");
        const parts = norm.split("/");
        return parts.slice(0, 4).join("/");
    }
    function bump(p, bytes) {
        const key = prefixOf(p);
        let rec = counts.get(key);
        if (!rec) {
            rec = { calls: 0, bytes: 0 };
            counts.set(key, rec);
        }
        rec.calls++;
        rec.bytes += bytes;
    }
    function flush() {
        try {
            const top = Array.from(counts.entries())
                .map(([prefix, r]) => ({ prefix, calls: r.calls, bytes: r.bytes }))
                .sort((a, b) => b.calls - a.calls)
                .slice(0, 12);
            const fg = fs.existsSync && fs.existsSync.__patchmodFreezeGuard;
            const line = JSON.stringify({
                ts: new Date().toISOString(),
                totalReads,
                totalExistsCounted: totalExists,
                freezeGuard: fg ? { underlying: fg.underlying, cacheHits: fg.cacheHits } : null,
                top,
            }) + "\n";
            fs.appendFileSync(outPath, line);
            if (typeof api.log === "function")
                api.log("read-probe", "flushed to " + outPath);
        }
        catch (_) {
            /* probe must never disturb the editor */
        }
    }
    if (typeof fs.readFileSync === "function") {
        const origRead = fs.readFileSync;
        const wrappedRead = function (p) {
            const r = origRead.apply(this, arguments);
            try {
                totalReads++;
                bump(p, r && typeof r.length === "number" ? r.length : 0);
            }
            catch (_) { }
            return r;
        };
        wrappedRead.__patchmodReadProbe = {
            flush,
            counts,
            totalReads: () => totalReads,
        };
        wrappedRead.__patchmodOrig = origRead;
        try {
            fs.readFileSync = wrappedRead;
        }
        catch (_) {
            return;
        }
    }
    if (typeof fs.existsSync === "function") {
        const origExists = fs.existsSync;
        const wrappedExists = function (p) {
            const r = origExists.apply(this, arguments);
            try {
                totalExists++;
            }
            catch (_) { }
            return r;
        };
        wrappedExists.__patchmodReadProbe = true;
        if (origExists.__patchmodFreezeGuard)
            wrappedExists.__patchmodFreezeGuard = origExists.__patchmodFreezeGuard;
        try {
            fs.existsSync = wrappedExists;
        }
        catch (_) {
            return;
        }
    }
    try {
        fs.appendFileSync(outPath, JSON.stringify({ ts: new Date().toISOString(), installed: true }) + "\n");
    }
    catch (_) {
        /* probe must never disturb the editor */
    }
    const timer = setInterval(flush, FLUSH_MS);
    if (timer && typeof timer.unref === "function")
        timer.unref();
    if (typeof api.mark === "function")
        api.mark("read-probe");
    if (typeof api.log === "function")
        api.log("read-probe", "active (sentinel present), writing " + outPath);
}
module.exports = readProbe;
