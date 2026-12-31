"use strict";
// cache-uptodate: external replacement for the cache-uptodate-fix and
// audio-skip static specs. CheckCacheUpToDate recomputes a content hash
// of the source and of every cached output on each call; a hash
// mismatch makes it delete the cache snapshot and report stale. This
// module installs the fast path that returns up-to-date early when the
// source is no newer than the .info snapshot file and every snapshot
// output still exists. Located by scanning the module exports for the
// CheckCacheUpToDate method name (numeric id is a manifest hint
// verified at build time by signatures.json).
//
// Semantics preserved from the static patch:
// - On a fast-path hit adopts the snapshot's stored infoMd5 when the
//   importer did not pre-set __infoMd5; pre-set values stay untouched.
// - A hit additionally requires a non-empty snapshot files list, a
//   snapshot path matching this source (when recorded), and every listed
//   output present with size > 0 (an empty list must not pass vacuously;
//   a truncated output must not pass as a hit).
// - Any doubt (missing fields, stat/read errors, snapshot without a
//   files list) falls through to the original method untouched.
// - The EGD audio caller reaches this same prototype method, which is
//   why the audio-skip caller-side duplicate spec is retired.
//
// Fail-safe: scan failure, missing host, or any internal error leaves
// stock behavior in place. Idempotent via api.has/mark and a branded
// wrapper on the prototype.
const protoScan = require("./_proto-scan");
const fcOpt = require("./_fc-opt");
function cacheUpToDate(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("cache-uptodate"))
        return;
    let opts = {};
    try {
        const ms = (api.manifest && api.manifest.modules) || [];
        for (const m of ms) {
            if (m && m.id === "cache-uptodate") {
                opts = m.options || {};
                break;
            }
        }
    }
    catch (_) { }
    const moduleId = typeof opts.moduleId === "number" ? opts.moduleId : 57706;
    const whenTimeoutMs = typeof opts.whenTimeoutMs === "number" ? opts.whenTimeoutMs : 8000;
    const log = (msg) => {
        try {
            if (api.log)
                api.log("cache-uptodate", msg);
        }
        catch (_) { }
    };
    const dlogEnabled = opts.dlog === true;
    function dlog(rec) {
        if (!dlogEnabled)
            return;
        try {
            const fs = require("fs");
            const os = require("os");
            const pathMod = require("path");
            fs.appendFileSync(pathMod.join(os.tmpdir(), "fc-cache-uptodate.jsonl"), JSON.stringify(Object.assign({ ts: Date.now() }, rec)) + "\n");
        }
        catch (_) { }
    }
    function fastPath(self, e, t, miss) {
        const fail = (reason) => {
            miss.push(reason);
            return false;
        };
        if (!t || typeof t !== "object")
            return fail("no-meta");
        if (!self || typeof self.GetFullPath !== "function" || typeof self.projectFolder !== "string")
            return fail("no-host");
        if (t.fileId === null || t.fileId === undefined)
            return fail("no-fileid");
        const fs = api.fs || require("fs");
        if (!fs ||
            typeof fs.statSync !== "function" ||
            typeof fs.readFileSync !== "function" ||
            typeof fs.existsSync !== "function")
            return fail("no-fs");
        const r = self.GetFullPath(e);
        const i = self.projectFolder + "Cache\\" + t.fileId;
        const o = i + ".info";
        const si = fcOpt.statNums(fs, r);
        const so = fcOpt.statNums(fs, o);
        if (!si || !so)
            return fail("stat-missing");
        const siNewer = si.mtimeNs !== undefined && so.mtimeNs !== undefined
            ? si.mtimeNs > so.mtimeNs || si.ctimeNs > so.ctimeNs
            : si.mtimeMs > so.mtimeMs;
        if (siNewer)
            return fail("source-newer");
        const snap = JSON.parse(fs.readFileSync(o, "utf8"));
        if (!snap || !Array.isArray(snap.files) || snap.files.length === 0)
            return fail("snap-no-files");
        if (typeof snap.path === "string" && snap.path !== "") {
            const normPath = (p) => String(p).replace(/\//g, "\\").toLowerCase();
            if (normPath(snap.path) !== normPath(r))
                return fail("snap-path-mismatch");
        }
        const outputsOk = snap.files.every((f) => {
            try {
                const st = fs.statSync(i + f.path);
                return !!st && typeof st.size === "number" && st.size > 0;
            }
            catch (_) {
                return false;
            }
        });
        if (!outputsOk)
            return fail("snap-output-missing");
        if ((typeof t.__infoMd5 !== "string" || t.__infoMd5.length === 0) &&
            typeof snap.infoMd5 === "string") {
            t.__infoMd5 = snap.infoMd5;
        }
        return true;
    }
    function install(exportsObj) {
        const found = protoScan.findMethodOwner(exportsObj, "CheckCacheUpToDate");
        if (!found) {
            log("host prototype not found (module " + moduleId + "), stock behavior");
            return;
        }
        const installed = protoScan.wrapOnce(found.owner, "CheckCacheUpToDate", "__patchmodCacheUptoDate", (orig) => function (e, t, _a) {
            const miss = [];
            try {
                if (fastPath(this, e, t, miss))
                    return true;
            }
            catch (err) {
                miss.push("throw:" + (err && err.message));
            }
            dlog({ miss: miss.join(",") || "unknown", fileId: t && t.fileId });
            return orig.apply(this, arguments);
        });
        if (installed) {
            if (typeof api.mark === "function")
                api.mark("cache-uptodate");
            log("CheckCacheUpToDate mtime fast path installed");
            dlog({ installed: true });
        }
    }
    try {
        if (typeof api.whenModule === "function") {
            api.whenModule(moduleId, install, whenTimeoutMs);
        }
        else if (typeof api.requireModule === "function") {
            install(api.requireModule(moduleId));
        }
        else {
            log("no module binding available, stock behavior");
        }
    }
    catch (err) {
        log("install failed, stock behavior: " + (err && err.message));
    }
}
module.exports = cacheUpToDate;
