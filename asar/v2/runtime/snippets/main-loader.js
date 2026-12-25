/* v2 asar-loader main-process bootstrap.
   Injected at background.js head by loader.spec.json (anchor M1).
   Fail-safe contract: any error -> identity/stock behavior; never throws
   into webpack code that follows.
   Modules dir: <resourcesPath>/LocalData/Utilities/_patchmods
   (manifest.json + modules/*.js, optional DISABLE kill switch).
   Test override: globalThis.__patchmodsDir. */
(function () {
    try {
        const g = globalThis;
        if (g.__patchLoaderMainV2)
            return;
        const log = function (m) {
            try {
                console.log("[patchmod] " + m);
            }
            catch (_) { }
        };
        const wraps = [];
        const loaded = new Set();
        const api = {
            ctx: "main",
            loaderVersion: 1,
            stockPackage: null,
            manifest: null,
            resourcesPath: (typeof process !== "undefined" && process.resourcesPath) || null,
            localDataDir: null,
            modulesDir: null,
            fs: null,
            path: null,
            electron: null,
            log: function (id, msg) {
                log(id + ": " + msg);
            },
            has: function (id) {
                return loaded.has(id);
            },
            mark: function (id) {
                loaded.add(id);
            },
            onProtocolWrap: function (fn) {
                if (typeof fn === "function")
                    wraps.push(fn);
            },
            wrapProtocol: function (handler) {
                let out = handler;
                for (let i = wraps.length - 1; i >= 0; i--) {
                    try {
                        out = wraps[i](out);
                    }
                    catch (e) {
                        log("protocol wrap failed: " + (e && e.message));
                    }
                }
                return out;
            },
        };
        g.__patchLoaderMainV2 = api;
        try {
            api.fs = require("fs");
            api.path = require("path");
        }
        catch (e) {
            log("main: fs/path unavailable, no-op (" + (e && e.message) + ")");
            return;
        }
        try {
            api.electron = require("electron");
        }
        catch (_) {
            api.electron = null;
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
            log("main: no _patchmods manifest found, stock behavior");
            return;
        }
        api.modulesDir = dir;
        api.localDataDir = api.path.join(dir, "..", "..");
        if (api.fs.existsSync(api.path.join(dir, "DISABLE"))) {
            log("main: DISABLE present, stock behavior");
            return;
        }
        let manifest;
        try {
            manifest = JSON.parse(api.fs.readFileSync(api.path.join(dir, "manifest.json"), "utf8"));
        }
        catch (e) {
            log("main: manifest unparseable, stock behavior (" + (e && e.message) + ")");
            return;
        }
        api.manifest = manifest;
        api.stockPackage = manifest.stockPackage || null;
        const mods = (manifest.modules || []).filter(function (m) {
            return m && m.file && m.contexts && m.contexts.indexOf("main") >= 0;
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
                log("main: module " + id + " failed: " + (e && e.message));
            }
        }
        log("main: ready (" + mods.length + " module(s) considered)");
        setTimeout(function () {
            const ready = "main: ready (" + mods.length + " module(s) considered)";
            const con = console;
            if (typeof con.userLog === "function")
                con.userLog("[patchmod] " + ready);
            else
                log(ready);
        }, 0);
    }
    catch (e) {
        try {
            console.log("[patchmod] main loader error (stock behavior): " + (e && e.message));
        }
        catch (_) { }
    }
})();
