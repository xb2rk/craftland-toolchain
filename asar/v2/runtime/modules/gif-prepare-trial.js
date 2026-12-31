// gif-prepare-trial: SENTINEL-GATED TRIAL (2026-12-31), dormant unless
// `gif-prepare-trial.enabled` exists in the _patchmods root (or modules/).
//
// Stock mechanism (1.20.4830487): the GIF handler (module 90389 export q == z)
// has a fast branch taken when its 4th argument is truthy — _importSingle
// passes `readOnly` there, so in the writable editor the branch never runs
// and every warm open re-extracts frames, re-packs the preview atlas and
// saves meta (measured: Steal-An-Egg 19 GIFs ~25.9s inner, Meta.Save x19).
// The branch only needs Cache/Gif/<fileId>/source.gif to exist; it reuses
// the cached copy and skips extraction/pack/save. GIF is also the only
// texture-family handler without an onPrepareImport hook (texture://sound
// register one), and _importSingle forwards prepared results as z's 5th
// argument which z ignores — so registering onPrepareImport alone changes
// nothing; the effective interception point is desc.onImport itself.
//
// This trial wraps the GIF desc's onImport: when the cached source.gif is
// fresh (same size as the gif, mtime not older than the gif), it calls the
// original with the 4th argument forced true (prepare branch); otherwise
// stock behavior untouched. Force-true is only safe because z reads that
// argument solely as its prepare-branch gate.
//
// Project root for Cache/Gif lookup comes from a capture wrap on the
// project module's _importSingle (this.projectFolder, same source
// cache-uptodate relies on): meta.path is empty at import time (measured
// 19/19 no-meta-path misses on Steal-An-Egg, 2026-12-31).
//
// Known risk the trial must measure: the prepare branch skips atlas packing
// and Y() preview sync, and fills info.spriteNames/SpriteID from the
// existing gfile only — on a warm open there is none, so those fields come
// back empty (GetOrPackSpriteID then returns "" for the GIF). Mitigation
// (2026-12-31): when the fast result lacks them, backfill from the on-disk
// Cache/Atlas/<AtlasUUID>/atlas.json spriteInfos, which is exactly the
// data the full branch would have produced for the same cached frames.
// Gate: bundle diff + gameview (docs/EDITOR-FLOW-MAP.md 13.4).
//
// Host binding: handler registry singleton (module 5729, exports.A) —
// GetDesc(GetGFileTypeFromExt(ext)) with a poll-retry (registrations run
// when the registration module loads, after 5729 may already be present).
// Fail-safe: any missing piece leaves stock behavior. Decisions are logged
// as JSONL to <os.tmpdir()>/fc-gif-prepare.jsonl (opts.logPath overrides).
"use strict";
const protoScan = require("./_proto-scan");
function gifPrepareTrial(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("gif-prepare-trial"))
        return;
    const fs = api.fs || require("fs");
    const pathMod = api.path || require("path");
    const os = require("os");
    if (!fs || typeof fs.existsSync !== "function" || !pathMod)
        return;
    let opts = {};
    try {
        const ms = (api.manifest && api.manifest.modules) || [];
        for (const m of ms) {
            if (m && m.id === "gif-prepare-trial") {
                opts = m.options || {};
                break;
            }
        }
    }
    catch (_) { }
    // Promotion switch: sentinel file OR manifest option enabled:true.
    // Flipping the option is the promotion act; deleting it (or reverting
    // the manifest) returns to sentinel-gated dormant.
    let enabled = opts.enabled === true;
    if (!enabled) {
        try {
            const dir = (api.modulesDir || "") + "";
            if (!dir)
                return;
            enabled =
                fs.existsSync(pathMod.join(dir, "gif-prepare-trial.enabled")) ||
                fs.existsSync(pathMod.join(dir, "modules", "gif-prepare-trial.enabled")) ||
                fs.existsSync(pathMod.join(dir, "..", "gif-prepare-trial.enabled"));
        }
        catch (_) {
            return;
        }
    }
    if (!enabled)
        return;
    const registryModuleId = typeof opts.registryModuleId === "number" ? opts.registryModuleId : 5729;
    const projectModuleId = typeof opts.projectModuleId === "number" ? opts.projectModuleId : 80115;
    const ext = typeof opts.ext === "string" && opts.ext ? opts.ext : "gif";
    const logPath = typeof opts.logPath === "string" && opts.logPath
        ? opts.logPath
        : pathMod.join(os.tmpdir(), "fc-gif-prepare.jsonl");
    const log = (rec) => {
        try {
            fs.appendFileSync(logPath, JSON.stringify(Object.assign({ ts: new Date().toISOString() }, rec)) + "\n");
        }
        catch (_) { }
    };
    const apiLog = (msg) => {
        try {
            if (api.log)
                api.log("gif-prepare-trial", msg);
        }
        catch (_) { }
    };
    let capturedRoot = null;
    function projectRootFromMetaPath(p) {
        if (typeof p !== "string" || !p)
            return null;
        const norm = p.replace(/\//g, "\\");
        const idx = norm.toLowerCase().lastIndexOf("\\assets\\");
        if (idx <= 0)
            return null;
        return norm.slice(0, idx);
    }
    function decide(assetPath, meta, readOnly, prepared) {
        if (readOnly)
            return { fast: false, reason: "already-readonly" };
        if (prepared !== undefined && prepared !== null)
            return { fast: false, reason: "prepared-set" };
        if (!meta || typeof meta !== "object")
            return { fast: false, reason: "no-meta" };
        const fileId = meta.fileId;
        if (fileId === null || fileId === undefined || fileId === "")
            return { fast: false, reason: "no-fileid" };
        const metaRoot = projectRootFromMetaPath(meta.path);
        const root = capturedRoot || metaRoot;
        if (!root)
            return { fast: false, reason: "no-project-root" };
        const gifPath = metaRoot && typeof meta.path === "string" && meta.path
            ? String(meta.path).replace(/\//g, "\\")
            : pathMod.join(root, String(assetPath || ""));
        const cachePath = pathMod.join(root, "Cache", "Gif", String(fileId), "source.gif");
        let sg, sc;
        try {
            sg = fs.statSync(gifPath);
        }
        catch (_) {
            return { fast: false, reason: "gif-stat-missing" };
        }
        try {
            sc = fs.statSync(cachePath);
        }
        catch (_) {
            return { fast: false, reason: "no-source-gif" };
        }
        if (!sg || !sc)
            return { fast: false, reason: "stat-missing" };
        if (sg.size !== sc.size)
            return { fast: false, reason: "size-mismatch" };
        if (typeof sg.mtimeMs === "number" && typeof sc.mtimeMs === "number" && sc.mtimeMs < sg.mtimeMs)
            return { fast: false, reason: "gif-newer" };
        return { fast: true, reason: "fresh" };
    }
    let descInstalled = false;
    let captureInstalled = false;
    function tryInstallDesc() {
        if (descInstalled)
            return true;
        try {
            if (typeof api.requireModule !== "function")
                return false;
            const reg = api.requireModule(registryModuleId);
            const A = reg && reg.A;
            if (!A || typeof A.GetDesc !== "function" || typeof A.GetGFileTypeFromExt !== "function")
                return false;
            const ft = A.GetGFileTypeFromExt(ext, false);
            const desc = A.GetDesc(ft);
            if (!desc || typeof desc.onImport !== "function")
                return false;
            if (desc.onImport.__patchmodGifTrial) {
                descInstalled = true;
                return true;
            }
            const orig = desc.onImport;
            const backfillFromAtlas = (res, metaArg) => {
                try {
                    if (!res || typeof res !== "object")
                        return;
                    const info = res.info;
                    if (!info || typeof info !== "object")
                        return;
                    if (info.SpriteID && Array.isArray(info.spriteNames) && info.spriteNames.length > 0)
                        return;
                    const atlasUuid = metaArg && (metaArg.AtlasUUID || (res.meta && res.meta.AtlasUUID));
                    const root = capturedRoot || projectRootFromMetaPath(metaArg && metaArg.path);
                    if (!atlasUuid || !root)
                        return;
                    const atlasBase = pathMod.join(root, "Cache", "Atlas");
                    const dirs = fs.readdirSync(atlasBase, { withFileTypes: true })
                        .filter((e) => e.isDirectory())
                        .map((e) => e.name);
                    const want = String(atlasUuid);
                    const dir = dirs.find((d) => d === want || d.endsWith(want) || want.endsWith(d));
                    if (!dir)
                        return;
                    const j = JSON.parse(fs.readFileSync(pathMod.join(atlasBase, dir, "atlas.json"), "utf8"));
                    const sprites = (j && j.spriteInfos) || [];
                    const names = sprites.map((s) => s && s.autoname).filter((n) => typeof n === "string" && n.length > 0);
                    if (!names.length)
                        return;
                    if (!Array.isArray(info.spriteNames) || info.spriteNames.length === 0)
                        info.spriteNames = names;
                    if (!info.SpriteID)
                        info.SpriteID = names[0];
                    log({ event: "backfilled", fileId: metaArg && metaArg.fileId, count: names.length });
                }
                catch (_) { }
            };
            const wrapped = async function (assetPath, meta, gfile, readOnly, prepared) {
                let fast = false;
                let reason = "passthrough";
                try {
                    const d = decide(assetPath, meta, readOnly, prepared);
                    fast = d.fast;
                    reason = d.reason;
                }
                catch (e) {
                    reason = "throw:" + (e && e.message);
                }
                log({ event: fast ? "hit" : "miss", reason, fileId: meta && meta.fileId, assetPath });
                if (fast) {
                    const res = await orig.call(this, assetPath, meta, gfile, true, prepared);
                    backfillFromAtlas(res, meta);
                    return res;
                }
                return orig.apply(this, arguments);
            };
            wrapped.__patchmodGifTrial = true;
            wrapped.__patchmodOrig = orig;
            desc.onImport = wrapped;
            descInstalled = true;
            if (typeof api.mark === "function")
                api.mark("gif-prepare-trial");
            log({ event: "installed", ext, fileType: String(ft) });
            apiLog("GIF onImport fast-path trial installed (source.gif freshness gate)");
            return true;
        }
        catch (_) {
            return false;
        }
    }
    function tryCaptureProject() {
        if (captureInstalled)
            return true;
        try {
            if (typeof api.requireModule !== "function")
                return false;
            const exp = api.requireModule(projectModuleId);
            const found = protoScan.findMethodOwner(exp, "_importSingle");
            if (!found)
                return false;
            const installed = protoScan.wrapOnce(found.owner, "_importSingle", "__patchmodGifTrialCapture", (orig) => function () {
                try {
                    if (this && typeof this.projectFolder === "string" && this.projectFolder)
                        capturedRoot = this.projectFolder;
                }
                catch (_) { }
                return orig.apply(this, arguments);
            });
            captureInstalled = installed;
            return installed;
        }
        catch (_) {
            return false;
        }
    }
    function tryAll() {
        const d = tryInstallDesc();
        const c = tryCaptureProject();
        return d && c;
    }
    if (!tryAll()) {
        try {
            if (typeof api.whenModule === "function") {
                api.whenModule(registryModuleId, () => tryAll(), 8000);
                api.whenModule(projectModuleId, () => tryAll(), 8000);
            }
        }
        catch (_) { }
        try {
            let tries = 0;
            const timer = setInterval(() => {
                tries++;
                if (tryAll() || tries >= 120) {
                    clearInterval(timer);
                    if (!descInstalled || !captureInstalled)
                        log({ event: "install-exhausted", descInstalled, captureInstalled });
                }
            }, 250);
            if (timer && typeof timer.unref === "function")
                timer.unref();
        }
        catch (_) { }
    }
}
module.exports = gifPrepareTrial;
