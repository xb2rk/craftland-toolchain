/* v2 asar-loader renderer bootstrap.
   Injected at editorview/gameview/index entry heads by loader.spec.json
   (anchor R1). Seeds a capture chunk so external renderer modules load
   synchronously during webpack chunk processing, before the entry module
   executes. Fail-safe: any error -> stock behavior; never throws into
   webpack code that follows.
   Resolution ladder: globalThis.__patchmodsDir (tests) ->
   process.resourcesPath/LocalData/Utilities/_patchmods -> __dirname up to
   app.asar + LocalData/Utilities/_patchmods. */
(function () {
    try {
        const g = globalThis;
        if (g.__patchLoaderRendererV2)
            return;
        const log = function (m) {
            try {
                console.log("[patchmod] " + m);
            }
            catch (_) { }
        };
        const orig = {
            warn: console.warn,
            log: console.log,
            error: console.error,
        };
        const loaded = new Set();
        const api = {
            ctx: "renderer",
            loaderVersion: 1,
            stockPackage: null,
            manifest: null,
            globalThis: globalThis,
            wr: undefined,
            fs: null,
            path: null,
            ipcRenderer: null,
            resourcesPath: (typeof process !== "undefined" && process.resourcesPath) || null,
            localDataDir: null,
            modulesDir: null,
            origConsole: orig,
            log: function (id, msg) {
                log(id + ": " + msg);
            },
            has: function (id) {
                return loaded.has(id);
            },
            mark: function (id) {
                loaded.add(id);
            },
            requireModule: function (id) {
                if (typeof api.wr !== "function")
                    throw new Error("webpack require (__patchWR) unavailable");
                return api.wr(id);
            },
            whenModule: function (id, fn, timeoutMs) {
                const timeout = typeof timeoutMs === "number" && timeoutMs > 0 ? timeoutMs : 5000;
                const attempt = function () {
                    try {
                        if (typeof api.wr === "function" && api.wr.m && api.wr.m[id]) {
                            fn(api.wr(id));
                            return true;
                        }
                    }
                    catch (e) {
                        log("whenModule " + id + " failed: " + (e && e.message));
                        return true;
                    }
                    return false;
                };
                if (attempt())
                    return true;
                const start = Date.now();
                let iv = null;
                try {
                    iv = setInterval(function () {
                        if (attempt()) {
                            clearInterval(iv);
                            return;
                        }
                        if (Date.now() - start >= timeout) {
                            clearInterval(iv);
                            log("whenModule " + id + " timed out, stock behavior");
                        }
                    }, 50);
                }
                catch (e) {
                    log("whenModule " + id + " polling unavailable: " + (e && e.message));
                    return false;
                }
                return true;
            },
        };
        g.__patchLoaderRendererV2 = api;
        const loadModules = function () {
            try {
                try {
                    api.fs = require("fs");
                    api.path = require("path");
                }
                catch (e) {
                    log("renderer: fs/path unavailable, no-op (" + (e && e.message) + ")");
                    return;
                }
                try {
                    const el = require("electron");
                    api.ipcRenderer = (el && el.ipcRenderer) || null;
                }
                catch (_) {
                    api.ipcRenderer = null;
                }
                let dir = null;
                const cands = [];
                if (typeof g.__patchmodsDir === "string" && g.__patchmodsDir)
                    cands.push(g.__patchmodsDir);
                if (api.resourcesPath) {
                    cands.push(api.path.join(api.resourcesPath, "LocalData", "Utilities", "_patchmods"));
                }
                if (typeof __dirname === "string") {
                    const idx = __dirname.indexOf("app.asar");
                    if (idx > 0) {
                        cands.push(api.path.join(__dirname.slice(0, idx), "LocalData", "Utilities", "_patchmods"));
                    }
                }
                for (let ci = 0; ci < cands.length; ci++) {
                    try {
                        if (api.fs.existsSync(api.path.join(cands[ci], "manifest.json"))) {
                            dir = cands[ci];
                            break;
                        }
                    }
                    catch (_) { }
                }
                if (!dir) {
                    log("renderer: no _patchmods manifest found, stock behavior");
                    return;
                }
                api.modulesDir = dir;
                api.localDataDir = api.path.join(dir, "..", "..");
                if (api.fs.existsSync(api.path.join(dir, "DISABLE"))) {
                    log("renderer: DISABLE present, stock behavior");
                    return;
                }
                const t0 = Date.now();
                let manifest;
                try {
                    manifest = JSON.parse(api.fs.readFileSync(api.path.join(dir, "manifest.json"), "utf8"));
                }
                catch (e) {
                    log("renderer: manifest unparseable, stock behavior (" + (e && e.message) + ")");
                    return;
                }
                if (Date.now() - t0 > 200) {
                    log("renderer: manifest read exceeded 200ms budget, stock behavior");
                    return;
                }
                api.manifest = manifest;
                api.stockPackage = manifest.stockPackage || null;
                const mods = (manifest.modules || []).filter(function (m) {
                    return m && m.file && m.contexts && m.contexts.indexOf("renderer") >= 0;
                });
                for (let mi = 0; mi < mods.length; mi++) {
                    const m = mods[mi];
                    const id = m.id || m.file;
                    const file = api.path.resolve(dir, m.file);
                    if (loaded.has(id))
                        continue;
                    try {
                        const fn = require(file);
                        if (typeof fn !== "function")
                            throw new Error("module does not export a function");
                        fn(api);
                        loaded.add(id);
                    }
                    catch (e) {
                        loaded.delete(id);
                        log("renderer: module " + id + " failed: " + (e && e.message));
                    }
                }
                log("renderer: ready (" + mods.length + " module(s) considered, wr=" + !!api.wr + ")");
                // Re-report on the next tick so the line lands after the FE logger
                // Init; route through console.userLog when present because the FE
                // transport drops plain "log" queue entries.
                setTimeout(function () {
                    const ready = "renderer: ready (" + mods.length + " module(s) considered, wr=" + !!api.wr + ")";
                    const con = console;
                    if (typeof con.userLog === "function")
                        con.userLog("[patchmod] " + ready);
                    else
                        log(ready);
                }, 0);
            }
            catch (e) {
                log("renderer loader error (stock behavior): " + (e && e.message));
            }
        };
        (g.webpackChunkFE = g.webpackChunkFE || []).push([
            [987654],
            {},
            function (a) {
                g.__patchWR = a;
                api.wr = a;
                try {
                    loadModules();
                }
                catch (e) {
                    log("renderer capture callback failed (stock behavior): " + (e && e.message));
                }
            },
        ]);
    }
    catch (e) {
        try {
            console.log("[patchmod] renderer loader error (stock behavior): " + (e && e.message));
        }
        catch (_) { }
    }
})();
