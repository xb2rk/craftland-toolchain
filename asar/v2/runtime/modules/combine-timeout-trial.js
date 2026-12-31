// combine-timeout-trial: SENTINEL-GATED TRIAL (2026-12-31), dormant unless
// `combine-timeout-trial.enabled` exists in the _patchmods root (or modules/).
//
// Measured hang (Steal-An-Egg, both with and without gif-prepare-trial):
// Run -> exportFCG completes (~2.9s), then exportMainScene sends exactly one
// RequestCombineMesh to EditorApp (parent=root scene, objects=1 entity
// "Decorations", blacklist=46, 564B payload) and never resolves — the unity
// bridge Request() has no timeout, so the build promise hangs forever at
// 0%. RequestLoadScene on the same bridge answers normally (8760ms), so the
// response path works; EditorApp simply never replies to this combine
// request. DigAPet's exportMainScene takes 68-117ms (no hang).
//
// This trial wraps the scene-editor class CombineMeshes method: if the
// original does not settle within opts.timeoutMs (default 15000), it falls
// back to exporting every blacklisted entity individually (synthesized
// blacks entries from the same getCombineBlackList map stock builds), so
// the build proceeds instead of hanging. Combined-mesh objects are dropped
// in fallback mode — content-level regression the trial must surface via
// bundle diff + gameview, not hide. Successes and timeouts are logged as
// JSONL to <os.tmpdir()>/fc-combine-trial.jsonl (opts.logPath overrides).
//
// Host binding: primary path resolves the DI singleton for token
// "reserved.mod.scene" (module 79392 exports.Ev, container module 32492
// exports.V — same shapes compile-dedupe binds through) and patches its
// prototype; fallback scans already-loaded webpack modules (api.wr.c) with
// _proto-scan. Static module ids for the class itself proved unreliable in
// the beautified editorview chunk, and requiring unloaded modules would
// run side effects, so only cached/registered instances are touched.
// Fail-safe: any error leaves stock behavior; a rejected original also
// falls back (logged), never propagates a trial-made failure downstream
// beyond what stock would have produced.
"use strict";
const protoScan = require("./_proto-scan");
function combineTimeoutTrial(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("combine-timeout-trial"))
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
            if (m && m.id === "combine-timeout-trial") {
                opts = m.options || {};
                break;
            }
        }
    }
    catch (_) { }
    // Promotion switch: sentinel file OR manifest option enabled:true.
    let enabled = opts.enabled === true;
    if (!enabled) {
        try {
            const dir = (api.modulesDir || "") + "";
            if (!dir)
                return;
            enabled =
                fs.existsSync(pathMod.join(dir, "combine-timeout-trial.enabled")) ||
                fs.existsSync(pathMod.join(dir, "modules", "combine-timeout-trial.enabled")) ||
                fs.existsSync(pathMod.join(dir, "..", "combine-timeout-trial.enabled"));
        }
        catch (_) {
            return;
        }
    }
    if (!enabled)
        return;
    const timeoutMs = typeof opts.timeoutMs === "number" && opts.timeoutMs > 0 ? opts.timeoutMs : 15000;
    const diModuleId = typeof opts.diModuleId === "number" ? opts.diModuleId : 32492;
    const tokenModuleId = typeof opts.tokenModuleId === "number" ? opts.tokenModuleId : 79392;
    const tokenFactoryModuleId = typeof opts.tokenFactoryModuleId === "number" ? opts.tokenFactoryModuleId : 71727;
    const tokenName = typeof opts.tokenName === "string" && opts.tokenName ? opts.tokenName : "reserved.mod.scene";
    const logPath = typeof opts.logPath === "string" && opts.logPath
        ? opts.logPath
        : pathMod.join(os.tmpdir(), "fc-combine-trial.jsonl");
    const log = (rec) => {
        try {
            fs.appendFileSync(logPath, JSON.stringify(Object.assign({ ts: new Date().toISOString() }, rec)) + "\n");
        }
        catch (_) { }
    };
    const apiLog = (msg) => {
        try {
            if (api.log)
                api.log("combine-timeout-trial", msg);
        }
        catch (_) { }
    };
    const TIMEOUT = Symbol("combine-timeout");
    function fallback(self, entities) {
        try {
            const map = new Map();
            if (self && typeof self.getCombineBlackList === "function") {
                for (const p of entities || [])
                    self.getCombineBlackList(p, map);
            }
            const blacks = [];
            for (const e of map.values()) {
                blacks.push({
                    entityId: e && e._entityId,
                    entity: e,
                    position: (e && e.position) || { x: 0, y: 0, z: 0 },
                    rotation: (e && e.rotation) || { x: 0, y: 0, z: 0, w: 1 },
                    scale: (e && e.scale) || { x: 1, y: 1, z: 1 },
                });
            }
            return { objects: [], blacks, warnings: ["combine-timeout-trial fallback"] };
        }
        catch (_) {
            return null;
        }
    }
    let installed = false;
    function installOnProto(proto, via) {
        if (!proto || typeof proto.CombineMeshes !== "function")
            return false;
        if (proto.CombineMeshes.__patchmodCombineTrial) {
            installed = true;
            return true;
        }
        const orig = proto.CombineMeshes;
        const wrapped = async function (entities, parent) {
            const t0 = Date.now();
            let timer = null;
            const timeoutP = new Promise((res) => {
                timer = setTimeout(() => res(TIMEOUT), timeoutMs);
            });
            const origP = Promise.resolve().then(() => orig.apply(this, arguments));
            origP.catch(() => undefined);
            let r;
            try {
                r = await Promise.race([origP, timeoutP]);
            }
            catch (e) {
                if (timer)
                    clearTimeout(timer);
                const fb = fallback(this, entities);
                log({
                    event: "error-fallback",
                    waitMs: Date.now() - t0,
                    error: String((e && e.message) || e),
                    objects: Array.isArray(entities) ? entities.length : -1,
                    fallbackBlacks: fb && fb.blacks ? fb.blacks.length : -1,
                });
                return fb;
            }
            if (timer)
                clearTimeout(timer);
            if (r === TIMEOUT) {
                const fb = fallback(this, entities);
                log({
                    event: "timeout",
                    waitMs: Date.now() - t0,
                    timeoutMs,
                    parent: parent && parent._entityId,
                    objects: Array.isArray(entities) ? entities.length : -1,
                    objectIds: Array.isArray(entities) ? entities.map((e) => e && e._entityId) : [],
                    fallbackBlacks: fb && fb.blacks ? fb.blacks.length : -1,
                });
                return fb;
            }
            log({
                event: "ok",
                waitMs: Date.now() - t0,
                objects: r && Array.isArray(r.objects) ? r.objects.length : -1,
                blacks: r && Array.isArray(r.blacks) ? r.blacks.length : -1,
            });
            return r;
        };
        wrapped.__patchmodCombineTrial = true;
        wrapped.__patchmodOrig = orig;
        proto.CombineMeshes = wrapped;
        installed = true;
        if (typeof api.mark === "function")
            api.mark("combine-timeout-trial");
        log({ event: "installed", via, timeoutMs });
        apiLog("CombineMeshes timeout trial installed via " + via + " (" + timeoutMs + "ms)");
        return true;
    }
    function safeRequire(id) {
        try {
            if (api.wr && api.wr.m && !api.wr.m[id])
                return null;
        }
        catch (_) { }
        try {
            return api.requireModule(id);
        }
        catch (_) {
            return null;
        }
    }
    function tryDI() {
        if (installed)
            return true;
        try {
            if (typeof api.requireModule !== "function")
                return false;
            const diExp = safeRequire(diModuleId);
            const container = diExp && diExp.V;
            if (!container || typeof container.Get !== "function")
                return false;
            const tokExp = safeRequire(tokenModuleId);
            let token = tokExp && tokExp.Ev;
            if (token === undefined || token === null) {
                const fExp = safeRequire(tokenFactoryModuleId);
                if (fExp && typeof fExp.f === "function")
                    token = fExp.f(tokenName);
            }
            if (token === undefined || token === null)
                return false;
            let inst = null;
            try {
                inst = container.Get(token);
            }
            catch (_) {
                return false;
            }
            if (!inst || (typeof inst !== "object" && typeof inst !== "function"))
                return false;
            return installOnProto(Object.getPrototypeOf(inst), "di");
        }
        catch (_) {
            return false;
        }
    }
    function tryScan() {
        if (installed)
            return true;
        try {
            const cache = api.wr && api.wr.c;
            if (!cache || typeof cache !== "object")
                return false;
            for (const id of Object.keys(cache)) {
                const rec = cache[id];
                const exp = rec && rec.exports;
                if (!exp)
                    continue;
                const found = protoScan.findMethodOwner(exp, "CombineMeshes");
                if (!found || !found.owner || typeof found.owner.CombineMeshes !== "function")
                    continue;
                if (installOnProto(found.owner, "wr-scan:" + id))
                    return true;
            }
            return false;
        }
        catch (_) {
            return false;
        }
    }
    function tryInstall() {
        return tryDI() || tryScan();
    }
    if (!tryInstall()) {
        try {
            let tries = 0;
            const timer = setInterval(() => {
                tries++;
                if (tryInstall() || tries >= 480) {
                    clearInterval(timer);
                    if (!installed)
                        log({ event: "install-exhausted" });
                }
            }, 250);
            if (timer && typeof timer.unref === "function")
                timer.unref();
        }
        catch (_) { }
    }
}
module.exports = combineTimeoutTrial;
