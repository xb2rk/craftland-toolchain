// compile-dedupe (v3 scheduler): serialize, coalesce and memoize editor
// compile calls. B3 redesign: default key is a SHA-256 over compiler
// CONTENT hash (recopies keep identical bytes) + normalized
// argv/cwd/kind + registration-normalized EditorGenSymbol.json (the
// compiler's own L3 canonicalization; raw EditorGen bytes churn every
// regen and are deliberately not hashed) + fcconfig.json content +
// .fcg/.fcc stamps + .ecad content hashes — one key aligned with the
// signature-skip spec instead of a second, divergent one. Distinct
// keys run sequentially through a
// tail chain (never two spawns at once); any GenerateEditorLib regen
// invalidates the memoize (fresh registration IDs must not pair with
// stale compiled outputs); memoize hits additionally
// require compiled outputs (ScriptManifest.json + EditorGen files) to
// still exist on disk, so a CompileInternal output wipe cannot turn a
// hit into a silent no-op. A queued call whose epoch moved only because
// of a regen RESCHEDULES (recompute key, spawn fresh) instead of failing:
// the epoch is split by cause — regen bumps `epoch`, an explicit
// CancelCompile bumps `cancelGen`. Only a genuine cancel while queued
// drops the call with an Error; a regen while queued (the common
// UI-save-then-Run race) must never surface as a spurious Run failure.
// publish/build/-c/strict preview always bypass.
//
// Audit instrumentation (2026-12-31): memo hits and coalesced calls log
// `memo-hit`/`coalesce` lines so memoize value can be measured on current
// stock, where CompileInternal wipes compiled outputs and regenerates the
// editor lib before every CallCompiler — both defeat cross-call memo hits
// by design (see docs/EDITOR-FLOW-MAP.md section 15.5).
//
// RETIRED from the manifest 2026-12-31 (file kept dormant): measured
// 7 spawns / 0 memo-hit / 0 coalesce in one DigAPet session (open +
// two MCP Runs) on stock 1.20.4830487. CompileInternal deletes the
// compiled outputs and calls GenerateEditorLib (which clears the memo)
// before its only CallCompiler call site, and stock gates
// (isCompiling/buildScope/compilingPromise) already serialize compiles,
// so memoize/coalesce are unreachable on current stock; purpose/trace/
// digest env tagging is recording-only telemetry (inert with the stock
// fccompile_external.exe). Re-enable only if direct CallCompiler
// callers appear or slot-wrapper telemetry pairing is required again.
//
// Purpose tagging: every spawn gets FCC_COMPILE_PURPOSE derived from the
// publish-route kind label (editor = direct/background compile, preview/
// build/publish = foreground Build-service compile; an existing purpose
// env wins). It is recorded by the slot wrapper telemetry only — routing
// is unchanged — and lets dedupe logs distinguish a user Run from a
// background editor compile. Note the save-time editor compile itself is
// suppressed at the source by the ui-autosave-no-compile catalog spec.
//
// Pairing contract: every spawn
// also carries FCC_TRACE_ID (caller/publish-route value when present,
// otherwise minted here per logical call; never minted for `-c`,
// mirroring publish-route) and FCC_EDITORGEN_DIGEST (SHA-256 of the
// registration-normalized EditorGenSymbol.json — the same value as
// the genSymbolNorm key part — superseding the boolean
// FCC_EDITORGEN_READY assertion for wrapper-side joins). The spawn
// log line gains trace=, editor= and a per-part key summary
// (exe/genSymbolNorm/fcconfig/scripts) so a dedupe key change can be
// attributed to an input part instead of a bare digest prefix.
// All pairing fields are recording-only: routing and key derivation
// are unchanged.
//
// Problem (live evidence): one UI save + Run triggers compiler spawns A
// (save-triggered), B (build-game), C (start-clients). This module wraps
// the host class prototype:
//   - awaits any in-flight GenerateEditorLib before spawning, and
//   - coalesces concurrent identical calls + memoizes the last successful
//     call for the same input key within the session.
// Fail-safe: no host found / no key / any error -> original behavior.
//
// Binding: in current stock the editorview host class is instantiated
// and registered in the DI container (exports.V) under the token from
// the token module (j_ / token factory f(tokenName)). Primary path
// resolves that DI singleton instance (immediately if already
// registered, else via OnRegistered), patches its prototype, and keeps
// the exports scan as a fallback for other stock/harness shapes.
//
// Success detection: stock CallCompiler resolves null on exit-code 0
// and Error objects on failure, so null counts as success unless
// options.successValues pins exact values.
"use strict";
const fcOpt = require("./_fc-opt");
function findHostClass(exportsObj) {
    if (!exportsObj || (typeof exportsObj !== "object" && typeof exportsObj !== "function"))
        return null;
    const candidates = [];
    try {
        candidates.push(exportsObj.default);
    }
    catch (_) { }
    try {
        for (const k of Object.keys(exportsObj))
            candidates.push(exportsObj[k]);
    }
    catch (_) { }
    for (const c of candidates) {
        if (typeof c !== "function")
            continue;
        const proto = c.prototype;
        if (proto && typeof proto.CallCompiler === "function")
            return c;
    }
    return null;
}
function isSuccessResult(res, successValues) {
    if (res instanceof Error)
        return false;
    if (Array.isArray(successValues) && successValues.length)
        return successValues.indexOf(res) >= 0;
    return res === null;
}
// mintTraceId creates one pairing trace id per logical compile
// call (fc-<randomUUID>). Caller-supplied ids always win; the
// publish-route `-c` convention (no trace on verdict/check runs)
// is honored by the caller not minting in that case.
function mintTraceId() {
    try {
        const c = require("crypto");
        if (c && typeof c.randomUUID === "function")
            return "fc-" + c.randomUUID();
    }
    catch (_) { }
    return "fc-" + Date.now().toString(36) + "-" + Math.floor(Math.random() * 1e9).toString(36);
}
// normalizedSymbolDigest hashes EditorGenSymbol.json with the same
// registration-suffix normalization defaultKey applies, returning
// "" when the symbol file is unreadable (pairing env then omitted).
function normalizedSymbolDigest(api, self) {
    try {
        const fs = (api && api.fs) || require("fs");
        const path = (api && api.path) || require("path");
        if (!fs || !path || !self || !self.editorGenPath)
            return "";
        const raw = String(fs.readFileSync(path.join(self.editorGenPath, "EditorGenSymbol.json"), "utf8"));
        const norm = raw.replace(/EDITOR_GEN_RESOURCE_REGISTERATION_ID[0-9A-Za-z]*/g, "EDITOR_GEN_RESOURCE_REGISTERATION_IDX");
        return require("crypto").createHash("sha256").update(norm).digest("hex");
    }
    catch (_) {
        return "";
    }
}
// withEditorDigest returns args cloned with FCC_EDITORGEN_DIGEST
// filled from the symbol file as it stands now. Without force it
// only fills an absent digest (entry path / bypass paths). With
// force it overwrites the currently stamped digest with a fresh
// one — used right before spawn, where the caller must pass force
// only when the stamp came from dedupe itself (never when the
// caller supplied the digest), so a regen while queued cannot
// pair a stale digest with fresh outputs (11.5 audit fix).
function withEditorDigest(args, api, self, force) {
    try {
        const opts = args[2] || {};
        const env = opts.env || {};
        if (env.FCC_EDITORGEN_DIGEST && !force)
            return args;
        const dig = normalizedSymbolDigest(api, self);
        if (!dig)
            return args;
        const cloned = args.slice();
        cloned[2] = Object.assign({}, opts, { env: Object.assign({}, env, { FCC_EDITORGEN_DIGEST: dig }) });
        return cloned;
    }
    catch (_) {
        return args;
    }
}
// keyPartsSummary renders the captured defaultKey parts for the
// spawn log: short-hash prefixes per part plus the scripts stamp
// count/hash, enough to attribute a key change to one input.
function keyPartsSummary(parts) {
    if (!parts)
        return "none";
    const bits = [];
    const short = (v) => (v ? String(v).slice(0, 12) : "");
    if (parts.exeContent)
        bits.push("exeContent=" + short(parts.exeContent));
    if (parts.genSymbolNorm)
        bits.push("genSymbolNorm=" + short(parts.genSymbolNorm));
    if (parts.fcconfig)
        bits.push("fcconfig=" + short(parts.fcconfig));
    if (parts.scriptsHash)
        bits.push("scripts=" + (parts.scriptsCount || "?") + "@" + short(parts.scriptsHash));
    return bits.length ? bits.join(",") : "none";
}
function defaultKey(self, api, args, partsOut) {
    try {
        const fs = api && api.fs;
        const path = api && api.path;
        if (!fs || !path || !self || !self.editorGenPath)
            return null;
        const crypto = require("crypto");
        const h = crypto.createHash("sha256");
        const part = (label, value) => {
            h.update(label);
            h.update("\0");
            h.update(value === undefined || value === null ? "" : String(value));
            h.update("\0");
            // Pairing diagnostics (11.5): capture short part values
            // for the spawn log; the scripts part is summarized by
            // count+hash below instead of a raw prefix.
            if (partsOut && label !== "scripts")
                partsOut[label] = value === undefined || value === null ? "" : String(value).slice(0, 12);
        };
        const exe = args && args[0] ? String(args[0]) : "";
        const argv = args && Array.isArray(args[1]) ? args[1].join(" ") : "";
        const cwd = args && args[2] && args[2].cwd ? String(args[2].cwd) : "";
        const env = (args && args[2] && args[2].env) || {};
        part("exe", exe);
        // Compiler identity by CONTENT, not stamp: Studio recopies the
        // binary between slots/sessions, which busts mtime-based stamps
        // even when the bytes are identical (measured 2026-12-23: stamp
        // segment flipped 8.6MB->12MB mid-session). Hashing the ~12MB exe
        // costs ~10ms against a multi-second compile. Oversize/unreadable
        // exe -> null key (no memoize, stock behavior).
        if (exe) {
            try {
                const st = fs.statSync(exe);
                if (!st || typeof st.size !== "number" || st.size > 64 * 1024 * 1024)
                    return null;
                part("exeContent", crypto.createHash("sha256").update(fs.readFileSync(exe)).digest("hex"));
            }
            catch (_) {
                return null;
            }
        }
        part("argv", argv);
        part("cwd", cwd);
        // editor/direct compiles and preview (Build-service) compiles run the
        // same emitter with the same argv/content identity; normalising the
        // kind label lets a foreground preview reuse an editor result (and
        // vice versa) instead of paying a second full compile. publish/build
        // never reach the key (they bypass), and strict preview bypasses too.
        part("kind", env.FCC_BUILD_KIND === "editor" || !env.FCC_BUILD_KIND ? "preview" : env.FCC_BUILD_KIND);
        part("phase310", env.FCC_PHASE310_ONLY || "");
        // EditorGen identity mirrors the compiler's L3 semantic key, NOT
        // raw bytes: GenerateEditorLib rewrites EditorGenLib.fcc and the
        // per-registration ID suffixes in EditorGenSymbol.json on every
        // regen (Math.random resource IDs), which made the old raw-hash
        // key miss 4/4 in measurement. The compiler canonicalizes symbol
        // bytes by rewriting every EDITOR_GEN_RESOURCE_REGISTERATION_ID
        // suffix to a constant (generation.NormalizeSymbolBytes); do the
        // same here and hash only the normalized symbol file. The raw
        // EditorGenLib.fcc is deliberately not hashed (signature-skip
        // dropped its equivalent segment for the same reason; semantic
        // EditorGen changes still surface via .fcg/.fcc/.ecad stamps and
        // the fcconfig content below).
        try {
            const symRaw = String(fs.readFileSync(path.join(self.editorGenPath, "EditorGenSymbol.json"), "utf8"));
            const symNorm = symRaw.replace(/EDITOR_GEN_RESOURCE_REGISTERATION_ID[0-9A-Za-z]*/g, "EDITOR_GEN_RESOURCE_REGISTERATION_IDX");
            const symDigest = crypto.createHash("sha256").update(symNorm).digest("hex");
            part("genSymbolNorm", symDigest);
            if (partsOut)
                partsOut.editorDigest = symDigest;
        }
        catch (_) {
            return null;
        }
        if (cwd) {
            try {
                part("fcconfig", crypto
                    .createHash("sha256")
                    .update(fs.readFileSync(path.join(cwd, "fcconfig.json")))
                    .digest("hex"));
            }
            catch (_) {
                part("fcconfig", "missing");
            }
        }
        const roots = [];
        if (cwd) {
            roots.push(path.join(cwd, "Assets"));
            roots.push(path.join(cwd, "Temp", "UGCLanguage", "packages"));
        }
        const stamps = [];
        let overflow = false;
        const walk = (dir) => {
            if (overflow)
                return;
            let ents;
            try {
                ents = fs.readdirSync(dir, { withFileTypes: true });
            }
            catch (_) {
                return;
            }
            for (const en of ents) {
                if (overflow)
                    return;
                const p = path.join(dir, en.name);
                const isDir = typeof en.isDirectory === "function" ? en.isDirectory() : false;
                const isFile = typeof en.isFile === "function" ? en.isFile() : false;
                if (isDir) {
                    walk(p);
                }
                else if (isFile &&
                    (en.name.endsWith(".fcg") || en.name.endsWith(".fcc") || en.name.endsWith(".ecad"))) {
                    if (stamps.length > 20000) {
                        overflow = true;
                        return;
                    }
                    const rel = cwd && p.startsWith(cwd) ? p.slice(cwd.length) : p;
                    if (en.name.endsWith(".ecad")) {
                        // Content hash (mirrors signature-skip): .ecad stamps are
                        // rewritten during play/save cycles and proved volatile.
                        try {
                            stamps.push(rel +
                                "=ecad:" +
                                crypto.createHash("sha256").update(fs.readFileSync(p)).digest("hex"));
                        }
                        catch (_) {
                            stamps.push(rel + "=ecad:nostamp");
                        }
                    }
                    else {
                        stamps.push(rel + "=" + (fcOpt.stampOf(fs, p) || "nostamp"));
                    }
                }
            }
        };
        for (const r of roots)
            walk(r);
        if (overflow)
            return null;
        stamps.sort();
        const stampsJoined = stamps.join(";");
        part("scripts", stampsJoined);
        if (partsOut) {
            partsOut.scriptsCount = String(stamps.length);
            partsOut.scriptsHash = crypto.createHash("sha256").update(stampsJoined).digest("hex");
        }
        return h.digest("hex");
    }
    catch (_) {
        return null;
    }
}
function compileDedupe(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("compile-dedupe"))
        return;
    let opts = {};
    try {
        const ms = (api.manifest && api.manifest.modules) || [];
        for (const m of ms) {
            if (m && m.id === "compile-dedupe") {
                opts = m.options || {};
                break;
            }
        }
    }
    catch (_) { }
    const hostModuleId = typeof opts.hostModuleId === "number" ? opts.hostModuleId : 26194;
    const diModuleId = typeof opts.diModuleId === "number" ? opts.diModuleId : 32492;
    const tokenModuleId = typeof opts.tokenModuleId === "number" ? opts.tokenModuleId : 95228;
    const tokenFactoryModuleId = typeof opts.tokenFactoryModuleId === "number" ? opts.tokenFactoryModuleId : 71727;
    const tokenName = typeof opts.tokenName === "string" ? opts.tokenName : "reserved.mod.ugclanguage";
    const whenTimeoutMs = typeof opts.whenTimeoutMs === "number" ? opts.whenTimeoutMs : 8000;
    const successValues = Array.isArray(opts.successValues) ? opts.successValues : null;
    let dlogPath = null;
    let dlogFileLines = 0;
    function dlog(msg) {
        try {
            if (api.log)
                api.log("compile-dedupe", msg);
        }
        catch (_) { }
        try {
            if (dlogFileLines >= 1000)
                return;
            const fs2 = api.fs || require("fs");
            const path2 = api.path || require("path");
            const os2 = require("os");
            if (!dlogPath)
                dlogPath = path2.join(os2.tmpdir(), "fc-compile-dedupe.log");
            fs2.appendFileSync(dlogPath, new Date().toISOString() + " " + msg + "\n");
            dlogFileLines++;
        }
        catch (_) { }
    }
    let armLogged = false;
    let firedLogged = false;
    let installLogged = false;
    let initLogged = false;
    let lastTimingMsg = "";
    let lastTimingLogAt = 0;
    function logTiming(ms, failed) {
        const msg = "GenerateEditorLib took " + ms + "ms" + (failed ? " FAILED" : " ok");
        const nowMs = Date.now();
        if (msg === lastTimingMsg && nowMs - lastTimingLogAt < 5000)
            return;
        lastTimingMsg = msg;
        lastTimingLogAt = nowMs;
        dlog(msg);
    }
    let installed = false;
    let diArmed = false;
    function hasFactory(id) {
        try {
            if (api.wr && api.wr.m)
                return !!api.wr.m[id];
        }
        catch (_) { }
        return true;
    }
    function safeRequire(id) {
        if (!hasFactory(id))
            return null;
        return api.requireModule(id);
    }
    function installOnProto(proto, via) {
        try {
            if (!proto || typeof proto.CallCompiler !== "function")
                return false;
            if (proto.CallCompiler.__patchmodDedupe) {
                installed = true;
                return true;
            }
            const origCall = proto.CallCompiler;
            const origGen = typeof proto.GenerateEditorLib === "function" ? proto.GenerateEditorLib : null;
            const origCancel = typeof proto.CancelCompile === "function" ? proto.CancelCompile : null;
            let lastGood = null;
            const inflightByKey = new Map();
            let tail = Promise.resolve();
            let epoch = 0;
            let cancelGen = 0;
            let regenP = null;
            if (origGen) {
                proto.GenerateEditorLib = function (...args) {
                    // Regen epoch guard (signature-skip hazard, retired
                    // 2026-12-23): a fresh EditorGen rewrites registration IDs,
                    // so compiled outputs memoized before the regen may no
                    // longer be pairable with the EditorGen now on disk (live
                    // symptom: HudAssetID empty / Failed to create CustomUI).
                    // Any regen therefore invalidates the memoize; concurrent
                    // coalescing and the tail-chain serialization are unaffected.
                    epoch++;
                    lastGood = null;
                    const t0 = Date.now();
                    const p = origGen.apply(this, args);
                    if (p && typeof p.then === "function") {
                        regenP = p;
                        const clear = () => {
                            if (regenP === p)
                                regenP = null;
                        };
                        p.then(clear, clear);
                        p.then(() => {
                            logTiming(Date.now() - t0);
                        }, () => {
                            logTiming(Date.now() - t0, true);
                        });
                    }
                    return p;
                };
            }
            if (origCancel && !origCancel.__patchmodDedupeCancel) {
                const wrappedCancel = function (...cargs) {
                    epoch++;
                    cancelGen++;
                    lastGood = null;
                    return origCancel.apply(this, cargs);
                };
                wrappedCancel.__patchmodDedupeCancel = true;
                proto.CancelCompile = wrappedCancel;
            }
            const outputsExistFor = (self) => {
                try {
                    const fsx = (api && api.fs) || require("fs");
                    const pathx = (api && api.path) || require("path");
                    const outDir = self && self.compiledOutputPath;
                    const genDir = self && self.editorGenPath;
                    if (!outDir || !genDir)
                        return true;
                    const nonEmpty = (p) => {
                        try {
                            const st = fsx.statSync(p);
                            return !!st && typeof st.isFile === "function" && st.isFile() && st.size > 0;
                        }
                        catch (_) {
                            return false;
                        }
                    };
                    return (nonEmpty(pathx.join(outDir, "ScriptManifest.json")) &&
                        nonEmpty(pathx.join(genDir, "EditorGenLib.fcc")) &&
                        nonEmpty(pathx.join(genDir, "EditorGenSymbol.json")));
                }
                catch (_) {
                    return false;
                }
            };
            const spawnTracked = async (self, args, key, runEpoch) => {
                const raw = origCall.apply(self, args);
                const heartbeatMs = typeof opts.heartbeatMs === "number" && opts.heartbeatMs > 0 ? opts.heartbeatMs : 10000;
                let hbTimer = null;
                const hbStart = Date.now();
                if (heartbeatMs > 0 && typeof setInterval === "function") {
                    hbTimer = setInterval(() => {
                        try {
                            console.log("[patchmod] compile-dedupe: compiling... " +
                                Math.round((Date.now() - hbStart) / 1000) +
                                "s");
                        }
                        catch (_) { }
                    }, heartbeatMs);
                    if (hbTimer && typeof hbTimer.unref === "function")
                        hbTimer.unref();
                }
                try {
                    const res = await raw;
                    if (isSuccessResult(res, successValues)) {
                        if (key !== null && epoch === runEpoch)
                            lastGood = { key, result: res };
                    }
                    else {
                        lastGood = null;
                    }
                    return res;
                }
                finally {
                    if (hbTimer)
                        clearInterval(hbTimer);
                }
            };
            proto.CallCompiler = async function (...args) {
                var _a, _b, _c, _d;
                const self = this;
                if (regenP) {
                    try {
                        await regenP;
                    }
                    catch (_) { }
                }
                const childOptions = args[2];
                const kind = (_a = childOptions === null || childOptions === void 0 ? void 0 : childOptions.env) === null || _a === void 0 ? void 0 : _a.FCC_BUILD_KIND;
                // Strict preview (phase310) always bypasses dedupe, for every
                // project: bypass is stock behavior, so generalizing the old
                // two-project hardcode can only lose memoization, never safety.
                const strictPreview = kind === "preview" &&
                    ((_d = childOptions === null || childOptions === void 0 ? void 0 : childOptions.env) === null || _d === void 0 ? void 0 : _d.FCC_PHASE310_ONLY) === "1";
                const existingPurpose = childOptions === null || childOptions === void 0 ? void 0 : (childOptions.env && childOptions.env.FCC_COMPILE_PURPOSE);
                const purpose = existingPurpose || (kind === "editor" || !kind ? "editor" : kind);
                // Pairing (11.5): one trace id per logical call.
                // Caller/process values win; minted here when absent
                // (the publish-route path only forwards fcTrace when
                // a probe supplied one, which production never does).
                // `-c` runs stay traceless per publish-route.
                const argvHasDashC = Array.isArray(args[1]) && args[1].includes("-c");
                let traceId = "";
                let hadCallerDigest = false;
                let argsWithPurpose = args;
                try {
                    const procEnv = typeof process !== "undefined" && process.env ? process.env : null;
                    const childEnv = (childOptions && childOptions.env) || null;
                    if (procEnv || childEnv) {
                        const baseEnv = Object.assign({}, procEnv || {}, childEnv || {});
                        if (!baseEnv.FCC_COMPILE_PURPOSE)
                            baseEnv.FCC_COMPILE_PURPOSE = purpose;
                        if (!baseEnv.FCC_TRACE_ID && !argvHasDashC)
                            baseEnv.FCC_TRACE_ID = mintTraceId();
                        traceId = baseEnv.FCC_TRACE_ID || "";
                        hadCallerDigest = !!baseEnv.FCC_EDITORGEN_DIGEST;
                        const cloned = args.slice();
                        cloned[2] = Object.assign({}, childOptions || {}, { env: baseEnv });
                        argsWithPurpose = withEditorDigest(cloned, api, self);
                    }
                }
                catch (_) { }
                if (kind === "publish" ||
                    kind === "build" ||
                    strictPreview ||
                    (Array.isArray(args[1]) && args[1].includes("-c"))) {
                    lastGood = null;
                    dlog("bypass purpose=" + purpose + " kind=" + (kind || "") + " trace=" + traceId);
                    return origCall.apply(self, argsWithPurpose);
                }
                let lastKeyParts = null;
                const computeKey = () => {
                    try {
                        if (typeof opts.keyFn === "function") {
                            lastKeyParts = null;
                            return opts.keyFn(self, api, argsWithPurpose);
                        }
                        const parts = {};
                        const k = defaultKey(self, api, argsWithPurpose, parts);
                        lastKeyParts = parts;
                        return k;
                    }
                    catch (_) {
                        return null;
                    }
                };
                const enqueueKey = computeKey();
                if (enqueueKey !== null) {
                    const existing = inflightByKey.get(enqueueKey);
                    if (existing) {
                        dlog("coalesce purpose=" + purpose + " kind=" + (kind || "") + " key=" + String(enqueueKey).slice(0, 12));
                        return existing;
                    }
                    if (lastGood && lastGood.key === enqueueKey && outputsExistFor(self)) {
                        dlog("memo-hit purpose=" + purpose + " kind=" + (kind || "") + " key=" + String(enqueueKey).slice(0, 12));
                        return lastGood.result;
                    }
                }
                const runCancelGen = cancelGen;
                const task = tail.then(async () => {
                    if (regenP) {
                        try {
                            await regenP;
                        }
                        catch (_) { }
                    }
                    // Genuine user cancel while queued: drop the call.
                    if (cancelGen !== runCancelGen)
                        return new Error("compile-dedupe: cancelled while queued");
                    // A regen moved the epoch while queued: reschedule —
                    // recompute the key against current inputs and spawn
                    // fresh (or take a memo hit). Never fail the caller
                    // for a background regen (UI-save-then-Run race).
                    const spawnEpoch = epoch;
                    const freshKey = computeKey();
                    if (freshKey !== null && lastGood && lastGood.key === freshKey && outputsExistFor(self)) {
                        dlog("memo-hit purpose=" + purpose + " kind=" + (kind || "") + " key=" + String(freshKey).slice(0, 12));
                        return lastGood.result;
                    }
                    // Refresh the pairing digest against the symbol
                    // as it stands at spawn (a regen may have landed
                    // while queued; freshKey was computed just above).
                    const spawnArgs = withEditorDigest(argsWithPurpose, api, self, !hadCallerDigest);
                    const spawnEnv = (spawnArgs[2] && spawnArgs[2].env) || {};
                    const editorPart = (lastKeyParts && lastKeyParts.editorDigest) || spawnEnv.FCC_EDITORGEN_DIGEST || "";
                    dlog("spawn purpose=" + purpose + " kind=" + (kind || "") + " key=" + (freshKey ? freshKey.slice(0, 12) : "null") +
                        " trace=" + traceId + " editor=" + editorPart.slice(0, 12) + " parts=" + keyPartsSummary(lastKeyParts));
                    return spawnTracked(self, spawnArgs, freshKey, spawnEpoch);
                });
                const settled = task.then((v) => v, (e) => {
                    throw e;
                });
                tail = settled.then(() => undefined, () => undefined);
                if (enqueueKey !== null) {
                    inflightByKey.set(enqueueKey, settled);
                    const clearInflight = () => {
                        if (inflightByKey.get(enqueueKey) === settled)
                            inflightByKey.delete(enqueueKey);
                    };
                    settled.then(clearInflight, clearInflight);
                }
                return settled;
            };
            proto.CallCompiler.__patchmodDedupe = true;
            installed = true;
            if (typeof api.mark === "function")
                api.mark("compile-dedupe");
            if (!installLogged) {
                installLogged = true;
                dlog("installed via=" + via + " hostModule=" + hostModuleId);
            }
            return true;
        }
        catch (_) {
            return false;
        }
    }
    function installFromInstance(inst) {
        try {
            if (!inst || (typeof inst !== "object" && typeof inst !== "function"))
                return false;
            return installOnProto(Object.getPrototypeOf(inst), "di-instance");
        }
        catch (_) {
            return false;
        }
    }
    function installFromExports(exp) {
        const HostClass = findHostClass(exp);
        if (!HostClass)
            return false;
        return installOnProto(HostClass.prototype, "exports-scan");
    }
    let retryTimer = null;
    function startInstallRetry() {
        if (installed || retryTimer)
            return;
        let tries = 0;
        try {
            retryTimer = setInterval(() => {
                tries++;
                try {
                    if (installed) {
                        clearInterval(retryTimer);
                        retryTimer = null;
                        return;
                    }
                    tryDI();
                    if (!installed) {
                        try {
                            installFromExports(safeRequire(hostModuleId));
                        }
                        catch (_) { }
                    }
                    if (installed) {
                        clearInterval(retryTimer);
                        retryTimer = null;
                        return;
                    }
                    if (tries >= 120) {
                        clearInterval(retryTimer);
                        retryTimer = null;
                        if (api.log)
                            dlog("install retry exhausted (60s), staying unpatched");
                    }
                }
                catch (_) { }
            }, 500);
            if (retryTimer && typeof retryTimer.unref === "function")
                retryTimer.unref();
        }
        catch (_) { }
    }
    function tryDI() {
        if (installed || diArmed)
            return true;
        let container = null;
        let token = null;
        try {
            const diExp = safeRequire(diModuleId);
            container = diExp && diExp.V;
        }
        catch (_) {
            return false;
        }
        if (!container || typeof container.Get !== "function")
            return false;
        try {
            const tokExp = safeRequire(tokenModuleId);
            token = tokExp && tokExp.j_;
        }
        catch (_) { }
        if (token === undefined || token === null) {
            try {
                const fExp = safeRequire(tokenFactoryModuleId);
                if (fExp && typeof fExp.f === "function")
                    token = fExp.f(tokenName);
            }
            catch (_) { }
        }
        if (token === undefined || token === null)
            return false;
        try {
            if (installFromInstance(container.Get(token)))
                return true;
        }
        catch (_) { }
        try {
            const reg = container.OnRegistered;
            if (reg && typeof reg.Listen === "function") {
                diArmed = true;
                if (!armLogged) {
                    armLogged = true;
                    dlog("DI armed (OnRegistered), waiting for ugclanguage registration");
                }
                reg.Listen((tok) => {
                    try {
                        if (tok !== undefined && tok !== null && tok !== token) {
                            try {
                                if (String(tok) !== String(token))
                                    return;
                            }
                            catch (_) {
                                return;
                            }
                        }
                        if (!firedLogged) {
                            firedLogged = true;
                            dlog("DI OnRegistered fired for ugclanguage token");
                        }
                        if (!installFromInstance(container.Get(token)) && !installed) {
                            if (api.log)
                                dlog("DI install attempt failed; will retry");
                            startInstallRetry();
                        }
                    }
                    catch (_) {
                        try {
                            startInstallRetry();
                        }
                        catch (_) { }
                    }
                });
                return true;
            }
        }
        catch (_) {
            diArmed = false;
        }
        return false;
    }
    function scheduleExports() {
        if (typeof api.whenModule !== "function")
            return;
        try {
            api.whenModule(hostModuleId, (exp) => {
                if (installed || diArmed)
                    return;
                if (tryDI())
                    return;
                installFromExports(exp);
            }, whenTimeoutMs);
        }
        catch (_) { }
    }
    let done = false;
    try {
        done = tryDI();
    }
    catch (_) { }
    if (!installed) {
        if (!initLogged) {
            initLogged = true;
            dlog("initial install attempt did not patch host (done=" + done + "); retrying");
        }
        try {
            installFromExports(safeRequire(hostModuleId));
        }
        catch (_) { }
        if (!installed) {
            scheduleExports();
            startInstallRetry();
        }
    }
}
module.exports = compileDedupe;
