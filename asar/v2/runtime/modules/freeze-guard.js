"use strict";
// freeze-guard: throttle synchronous existsSync polling on the
// renderer main thread.
//
//   - NEGATIVE existsSync results are cached per path for 75ms.
//   - POSITIVE results are never cached (always a live syscall), so
//     deletions are observed immediately.
//   - Project imports probe destination names before copy then read
//     the file and its sidecar immediately: assets/cache/temp/.meta
//     paths and _patchmods paths stay live.
//   - Non-string paths (Buffer/URL) pass through untouched, cache size
//     is capped FIFO, and any internal error falls back to the
//     original function.
//
// readFileSync is deliberately NOT wrapped: content caching would
// serve stale bytes.
//
// RETIRED 2026-12-23 (removed from manifest; file kept dormant):
// only NEGATIVE results are cached, and live measurement showed
// 592 cache hits out of 128,903 existsSync calls (0.5%) while still
// wrapping every fs mutator. The sync existsSync storm is dominated
// by positive results and deliberately-excluded live paths
// (assets/cache/temp/.meta), which this design may never cache — so
// it cannot materially reduce renderer blocking. Re-enable only
// with call-site tracing that identifies a hot negative-polling path.
function freezeGuard(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("freeze-guard"))
        return;
    const fs = api.fs || require("fs");
    if (!fs || typeof fs.existsSync !== "function")
        return;
    const orig = fs.existsSync;
    if (orig.__patchmodFreezeGuard) {
        if (typeof api.mark === "function")
            api.mark("freeze-guard");
        return;
    }
    const CACHE_MS = 75;
    const MAX_ENTRIES = 1024;
    const negative = new Map();
    const stats = { underlying: 0, cacheHits: 0 };
    const wrapped = function (p) {
        try {
            if (typeof p !== "string") {
                stats.underlying++;
                return orig.call(this, p);
            }
            if (p.indexOf("_patchmods") !== -1 ||
                /(?:^|[\\/])(?:assets|cache|temp[\\/](?:build|release|prebuild|debug|packagehistory))(?:[\\/]|$)|\.meta$/i.test(p)) {
                stats.underlying++;
                return orig.call(this, p);
            }
            const now = Date.now();
            const expiry = negative.get(p);
            if (expiry !== undefined) {
                if (expiry > now) {
                    stats.cacheHits++;
                    // LRU: refresh insertion order on a hit so hot polled paths survive
                    // capacity eviction longer than one-shot paths.
                    negative.delete(p);
                    negative.set(p, expiry);
                    return false;
                }
                negative.delete(p);
            }
            stats.underlying++;
            const exists = orig.call(this, p);
            if (!exists) {
                if (negative.size >= MAX_ENTRIES) {
                    const first = negative.keys().next().value;
                    if (first !== undefined)
                        negative.delete(first);
                }
                negative.set(p, Date.now() + CACHE_MS);
            }
            return exists;
        }
        catch (_) {
            return orig.call(this, p);
        }
    };
    const invalidateNegative = (p0) => {
        try {
            const key = String(p0);
            negative.delete(key);
            const locked = key.endsWith("/") || key.endsWith("\\");
            if (!locked) {
                for (const k of Array.from(negative.keys())) {
                    if (k.startsWith(key + "/") || k.startsWith(key + "\\"))
                        negative.delete(k);
                }
            }
        }
        catch (_) { }
    };
    const mutators = [
        "writeFileSync",
        "writeFile",
        "appendFileSync",
        "mkdirSync",
        "renameSync",
        "unlinkSync",
        "rmSync",
        "copyFileSync",
    ];
    for (const name of mutators) {
        const origFn = fs[name];
        if (typeof origFn !== "function" || origFn.__patchmodFreezeGuardWrite)
            continue;
        const wrappedFn = function (...args) {
            const result = origFn.apply(this, args);
            try {
                if (name === "renameSync") {
                    invalidateNegative(args[0]);
                    invalidateNegative(args[1]);
                }
                else if (name === "copyFileSync") {
                    invalidateNegative(args[1]);
                }
                else {
                    invalidateNegative(args[0]);
                }
            }
            catch (_) { }
            return result;
        };
        wrappedFn.__patchmodFreezeGuardWrite = true;
        wrappedFn.__patchmodOrig = origFn;
        try {
            fs[name] = wrappedFn;
        }
        catch (_) { }
    }
    wrapped.__patchmodFreezeGuard = stats;
    wrapped.__patchmodOrig = orig;
    try {
        fs.existsSync = wrapped;
    }
    catch (_) {
        return;
    }
    if (typeof api.mark === "function")
        api.mark("freeze-guard");
    if (typeof api.log === "function")
        api.log("freeze-guard", "existsSync negative-cache installed (75ms TTL)");
}
module.exports = freezeGuard;
