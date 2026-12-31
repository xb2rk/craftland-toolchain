"use strict";
// import-observer: read-only recon probe for project load/import (editor-flow slice).
//
//   - ACTIVE only when a sentinel file `import-observer.enabled` exists in the
//     _patchmods root or its modules/ subdir, or env FCC_IMPORT_OBSERVER=1,
//     or manifest options.enabled === true. Otherwise installs nothing.
//   - When active: pass-through timing wrappers only — never alters arguments,
//     return values, ordering, or cache behavior. Any internal error is swallowed.
//   - Measures, per renderer window: LoadProject/loadProject phases, the llf
//     prepared-vs-loop split (from progress fractions), per-extension
//     importSingle/_importSingle timings (mutex wait = outer - inner),
//     importFolder/loadLibrary/CheckCacheUpToDate/SaveCacheInfo timings,
//     Meta.Save + fs.writeFileSync counts by suffix, child_process
//     execFile/spawn by exe basename, and Unity bridge Message counts.
//   - Output: JSONL appended to <os.tmpdir()>/fc-import-observer.jsonl
//     (override with manifest options.outPath).
//
// Binding (numeric module ids are manifest hints, verified by prototype scan):
//   - project module 80115 (exports.J = project class): loadLastExistingFiles,
//     _importSingle/importSingle, importFolder, loadLibrary, CheckCacheUpToDate,
//     SaveCacheInfo, LoadProject/loadProject.
//   - meta module 49618 (exports.X): prototype Save.
//   - unity bridge module 93161: prototype Message (owner found by SetUnityInstance).
const protoScan = require("./_proto-scan");

function importObserver(api) {
  if (!api || api.ctx !== "renderer") return;
  if (typeof api.has === "function" && api.has("import-observer")) return;

  const fs = api.fs || require("fs");
  const pathMod = api.path || require("path");
  const os = require("os");
  const perf =
    typeof performance !== "undefined" && performance && typeof performance.now === "function"
      ? performance
      : { now: () => Date.now() };

  let opts = {};
  try {
    const ms = (api.manifest && api.manifest.modules) || [];
    for (const m of ms) {
      if (m && m.id === "import-observer") {
        opts = m.options || {};
        break;
      }
    }
  } catch (_) {}

  try {
    const dir = (api.modulesDir || "") + "";
    const sentinel =
      opts.enabled === true ||
      (typeof process !== "undefined" && process.env && process.env.FCC_IMPORT_OBSERVER === "1") ||
      (!!dir &&
        (fs.existsSync(pathMod.join(dir, "import-observer.enabled")) ||
          fs.existsSync(pathMod.join(dir, "modules", "import-observer.enabled"))));
    if (!sentinel) return;
  } catch (_) {
    return;
  }

  const outPath =
    typeof opts.outPath === "string" && opts.outPath
      ? opts.outPath
      : pathMod.join(os.tmpdir(), "fc-import-observer.jsonl");
  const slowImportMs = typeof opts.slowImportMs === "number" ? opts.slowImportMs : 30;
  const slowPhaseMs = typeof opts.slowPhaseMs === "number" ? opts.slowPhaseMs : 100;
  const flushMs = typeof opts.flushMs === "number" && opts.flushMs > 0 ? opts.flushMs : 5000;
  const projectModuleId = typeof opts.projectModuleId === "number" ? opts.projectModuleId : 80115;
  const unityModuleId = typeof opts.unityModuleId === "number" ? opts.unityModuleId : 93161;
  const metaModuleId = typeof opts.metaModuleId === "number" ? opts.metaModuleId : 49618;
  const whenTimeoutMs = typeof opts.whenTimeoutMs === "number" ? opts.whenTimeoutMs : 15000;

  const href = (() => {
    try {
      return String((typeof location !== "undefined" && location.href) || "");
    } catch (_) {
      return "";
    }
  })();
  const sid =
    "io-" +
    (typeof process !== "undefined" && process.pid ? String(process.pid) : "?") +
    "-" +
    Math.floor(Math.random() * 1e9).toString(36);
  const winKind = href.includes("debugView")
    ? "debugView"
    : href.includes("gameview")
      ? "gameview"
      : href.includes("editorview")
        ? "editorview"
        : "other";

  const agg = {
    phases: {}, // name -> {count,totalMs,maxMs}
    importByExt: {}, // ext -> {count,totalMs,maxMs,innerMs,waitMs,slow,metaSaves}
    spawns: {}, // exe -> {count,totalMs,maxMs}
    unityMsgs: {}, // method -> {count,bytes}
    fsWrites: {}, // suffix -> {count,bytes,totalMs}
    metaSaves: 0,
    checkCache: { count: 0, totalMs: 0, maxMs: 0 },
    saveCacheInfo: { count: 0, totalMs: 0, maxMs: 0 },
  };
  let slowBuffer = [];
  let progressMarks = {};

  function emit(rec) {
    try {
      fs.appendFileSync(
        outPath,
        JSON.stringify(Object.assign({ ts: new Date().toISOString(), sid, win: winKind }, rec)) + "\n",
      );
    } catch (_) {
      /* probe must never disturb the editor */
    }
  }
  function bump(map, key, ms) {
    const r = map[key] || (map[key] = { count: 0, totalMs: 0, maxMs: 0 });
    r.count++;
    r.totalMs += ms;
    if (ms > r.maxMs) r.maxMs = ms;
  }
  function relOf(self, p) {
    try {
      const s = String(p || "");
      const root = self && typeof self.projectFolder === "string" ? self.projectFolder : "";
      if (root && s.startsWith(root)) return s.slice(root.length).replace(/\\/g, "/");
      return s.replace(/\\/g, "/");
    } catch (_) {
      return String(p || "");
    }
  }
  function extOf(p) {
    const s = String(p || "");
    const dot = s.lastIndexOf(".");
    const slash = Math.max(s.lastIndexOf("/"), s.lastIndexOf("\\"));
    if (dot < 0 || dot < slash || dot === s.length - 1) return "<none>";
    return s.slice(dot + 1).toLowerCase();
  }
  function flush(reason) {
    try {
      const importByExt = {};
      for (const k of Object.keys(agg.importByExt)) {
        const r = agg.importByExt[k];
        importByExt[k] = Object.assign({}, r, {
          waitMs: Math.max(0, (r.outerMs || 0) - (r.innerMs || 0)),
        });
        delete importByExt[k].outerMs;
        delete importByExt[k]._lastInnerMs;
      }
      const rec = {
        type: "agg",
        reason: reason || "interval",
        phases: agg.phases,
        importByExt,
        spawns: agg.spawns,
        unityMsgs: agg.unityMsgs,
        fsWrites: agg.fsWrites,
        metaSaves: agg.metaSaves,
        checkCache: agg.checkCache,
        saveCacheInfo: agg.saveCacheInfo,
        slow: slowBuffer.slice(-40),
      };
      slowBuffer = [];
      emit(rec);
    } catch (_) {}
  }
  function slow(rec) {
    slowBuffer.push(rec);
    if (slowBuffer.length > 400) slowBuffer = slowBuffer.slice(-200);
  }

  // Wrap an async-or-sync prototype method with timing; preserves this/args/result/errors.
  function timed(owner, name, brand, handler) {
    return protoScan.wrapOnce(owner, name, brand, (orig) =>
      function () {
        const t0 = perf.now();
        const self = this;
        const args = arguments;
        let done = false;
        const finish = (ret) => {
          if (done) return ret;
          done = true;
          try {
            handler(self, args, perf.now() - t0, ret);
          } catch (_) {}
          return ret;
        };
        let ret;
        try {
          ret = orig.apply(self, args);
        } catch (e) {
          finish(undefined);
          throw e;
        }
        if (ret && typeof ret.then === "function") {
          return ret.then(
            (v) => finish(v),
            (e) => {
              finish(undefined);
              throw e;
            },
          );
        }
        return finish(ret);
      },
    );
  }

  // ---- fs.writeFileSync counting (pass-through) ----
  let fsWriteSnap = () => ({});
  try {
    if (typeof fs.writeFileSync === "function" && !fs.writeFileSync.__patchmodImportObserver) {
      const origWrite = fs.writeFileSync;
      const wrapped = function (p) {
        const t0 = perf.now();
        const r = origWrite.apply(this, arguments);
        try {
          const s = String(p || "");
          const key = s.endsWith(".meta")
            ? ".meta"
            : s.endsWith(".info")
              ? ".info"
              : s.endsWith("imageInfo.json")
                ? "imageInfo.json"
                : s.endsWith("filecahce.json")
                  ? "filecahce.json"
                  : s.endsWith("fcconfig.json")
                    ? "fcconfig.json"
                    : s.endsWith("main.gproj")
                      ? "main.gproj"
                      : "other";
          let bytes = 0;
          try {
            const d = arguments[1];
            if (typeof d === "string" || (d && typeof d.length === "number")) bytes = d.length;
          } catch (_) {}
          const rec = agg.fsWrites[key] || (agg.fsWrites[key] = { count: 0, bytes: 0, totalMs: 0 });
          rec.count++;
          rec.bytes += bytes;
          rec.totalMs += perf.now() - t0;
        } catch (_) {}
        return r;
      };
      wrapped.__patchmodImportObserver = true;
      wrapped.__patchmodOrig = origWrite;
      fs.writeFileSync = wrapped;
      fsWriteSnap = () => {
        const out = {};
        for (const k of Object.keys(agg.fsWrites)) out[k] = agg.fsWrites[k].count;
        return out;
      };
    }
  } catch (_) {}

  // ---- child_process execFile/spawn counting (pass-through) ----
  try {
    const cp = require("child_process");
    if (cp && typeof cp.execFile === "function" && !cp.execFile.__patchmodImportObserver) {
      const origExecFile = cp.execFile;
      const wrappedExecFile = function () {
        const args = Array.prototype.slice.call(arguments);
        const exe = args[0] ? pathMod.basename(String(args[0])) : "?";
        const argv = Array.isArray(args[1]) ? args[1] : [];
        const t0 = perf.now();
        const finish = (err) => {
          try {
            const ms = perf.now() - t0;
            bump(agg.spawns, exe, ms);
            emit({
              type: "spawn",
              kind: "execFile",
              exe,
              argc: argv.length,
              modes: argv.filter((a) => typeof a === "string" && a.startsWith("-")).slice(0, 4),
              firstArg: argv.length ? pathMod.basename(String(argv[0])) : "",
              ms: Math.round(ms * 10) / 10,
              failed: !!err,
            });
          } catch (_) {}
        };
        if (typeof args[args.length - 1] === "function") {
          const origCb = args[args.length - 1];
          args[args.length - 1] = function (err) {
            finish(err);
            return origCb.apply(this, arguments);
          };
          const r = origExecFile.apply(this, args);
          wrappedExecFile.__patchmodImportObserver = true;
          return r;
        }
        const child = origExecFile.apply(this, args);
        try {
          if (child && typeof child.on === "function") {
            child.on("close", (code) => finish(code ? new Error("exit " + code) : null));
          }
        } catch (_) {}
        wrappedExecFile.__patchmodImportObserver = true;
        return child;
      };
      wrappedExecFile.__patchmodImportObserver = true;
      wrappedExecFile.__patchmodOrig = origExecFile;
      cp.execFile = wrappedExecFile;
    }
    if (cp && typeof cp.spawn === "function" && !cp.spawn.__patchmodImportObserver) {
      const origSpawn = cp.spawn;
      const wrappedSpawn = function () {
        const exe = arguments[0] ? pathMod.basename(String(arguments[0])) : "?";
        const argv = Array.isArray(arguments[1]) ? arguments[1] : [];
        const t0 = perf.now();
        const child = origSpawn.apply(this, arguments);
        try {
          if (child && typeof child.on === "function") {
            child.on("exit", (code) => {
              try {
                const ms = perf.now() - t0;
                bump(agg.spawns, exe, ms);
                emit({
                  type: "spawn",
                  kind: "spawn",
                  exe,
                  argc: argv.length,
                  dashC: argv.indexOf("-c") >= 0,
                  ms: Math.round(ms * 10) / 10,
                  code: code === null ? -1 : code,
                });
              } catch (_) {}
            });
          }
        } catch (_) {}
        return child;
      };
      wrappedSpawn.__patchmodImportObserver = true;
      wrappedSpawn.__patchmodOrig = origSpawn;
      cp.spawn = wrappedSpawn;
    }
  } catch (_) {}

  // ---- meta Save counting ----
  function installMeta(exportsObj) {
    try {
      const cls = exportsObj && (exportsObj.X || exportsObj.default);
      const proto = cls && cls.prototype;
      if (!proto) return;
      timed(proto, "Save", "__patchmodImportObserverMetaSave", (self, args, ms) => {
        agg.metaSaves++;
        if (ms > slowPhaseMs) {
          slow({ type: "slowMetaSave", ms: Math.round(ms * 10) / 10, ext: extOf(args[0]) });
        }
      });
    } catch (_) {}
  }

  // ---- Sentry WrapSpan/WrapTransaction timing (Build/Run spans) ----
  let spansInstalled = false;
  function spanNameOf(a) {
    try {
      if (typeof a === "string") return a;
      if (a && typeof a === "object") return String(a.name || a.op || "?");
    } catch (_) {}
    return "?";
  }
  function installSpansOnProto(proto) {
    if (!proto || spansInstalled) return false;
    if (typeof proto.WrapSpan !== "function" && typeof proto.WrapTransaction !== "function") return false;
    let any = false;
    const interesting = new Set([
      "build",
      "exportFCG",
      "compile",
      "resourceExport",
      "finalExport",
      "exportMainScene",
      "modExport",
      "exportUI",
      "locExport",
      "mergeGamedata",
      "finalizeLocData",
      "visit",
      "atlas",
      "strategy",
      "meshCombine",
      "mergeModel",
      "packScene",
      "buildPreview",
      "rungame",
      "applyForServer",
      "uploadGSResource",
      "publishDirect",
      "publishCenter",
      "callCompiler",
    ]);
    any =
      timed(proto, "WrapSpan", "__patchmodImportObserverWrapSpan", (self, args, ms) => {
        const name = spanNameOf(args[1]);
        bump(agg.phases, "span:" + name, ms);
        if (ms >= slowPhaseMs || interesting.has(name)) {
          emit({ type: "span", name, ms: Math.round(ms * 10) / 10 });
        }
      }) || any;
    any =
      timed(proto, "WrapTransaction", "__patchmodImportObserverWrapTransaction", (self, args, ms) => {
        const name = spanNameOf(args[0]);
        bump(agg.phases, "tx:" + name, ms);
        emit({ type: "span", name: "tx:" + name, ms: Math.round(ms * 10) / 10 });
      }) || any;
    if (any) {
      spansInstalled = true;
      emit({ type: "spansInstalled", win: winKind });
    }
    return any;
  }
  function installSpansViaDi() {
    try {
      if (typeof api.requireModule !== "function") return false;
      const sentryMod = api.requireModule(typeof opts.sentryModuleId === "number" ? opts.sentryModuleId : 85941);
      const cls = sentryMod && (sentryMod.u || sentryMod.default);
      if (cls && cls.prototype && installSpansOnProto(cls.prototype)) return true;
      const containerMod = api.requireModule(
        typeof opts.diModuleId === "number" ? opts.diModuleId : 32492,
      );
      const tokenMod = api.requireModule(
        typeof opts.sentryTokenModuleId === "number" ? opts.sentryTokenModuleId : 56984,
      );
      const container = containerMod && containerMod.V;
      const token = tokenMod && tokenMod.$u;
      if (container && token && typeof container.Get === "function") {
        const inst = container.Get(token);
        if (inst) return installSpansOnProto(Object.getPrototypeOf(inst));
      }
    } catch (_) {}
    return false;
  }
  function scheduleSpans() {
    if (winKind === "index") return;
    let tries = 0;
    const attempt = () => {
      if (spansInstalled) return;
      tries++;
      if (installSpansViaDi()) return;
      if (tries < 120) {
        const t = setTimeout(attempt, 500);
        if (t && typeof t.unref === "function") t.unref();
      }
    };
    attempt();
  }

  // ---- Unity bridge Message counting ----
  function installUnity(exportsObj) {
    try {
      const found = protoScan.findMethodOwner(exportsObj, "SetUnityInstance");
      if (!found || !found.owner) return;
      const pendingUnityRequests = new Map();
      const capList = (a) => (Array.isArray(a) && a.length > 200 ? a.slice(0, 200) : a);
      timed(found.owner, "Message", "__patchmodImportObserverUnityMessage", (self, args, ms) => {
        const method = String(args[0] || "");
        let key = method;
        let bytes = 0;
        try {
          const t = args[1];
          if (method === "OnRequestMsg" && typeof t === "string") {
            const j = JSON.parse(t);
            if (j && j.method) {
              key = "Request:" + j.method;
              if (j.reqId !== undefined && j.reqId !== null) {
                pendingUnityRequests.set(String(j.reqId), { method: j.method, at: perf.now() });
                if (j.method === "RequestCombineMesh") {
                  let inner = null;
                  try {
                    inner = typeof j.payload === "string" ? JSON.parse(j.payload) : j.payload;
                  } catch (_) {}
                  emit({
                    type: "unityRequest",
                    method: j.method,
                    reqId: j.reqId,
                    parent: inner && inner.parent,
                    objects: capList(inner && inner.objects),
                    objectsCount: inner && Array.isArray(inner.objects) ? inner.objects.length : -1,
                    blacklist: capList(inner && inner.blacklist),
                    blacklistCount: inner && Array.isArray(inner.blacklist) ? inner.blacklist.length : -1,
                    payloadBytes: typeof j.payload === "string" ? j.payload.length : -1,
                  });
                }
              }
            }
          }
          if (Array.isArray(t)) {
            bytes += t[0] && typeof t[0].length === "number" ? t[0].length : 0;
            bytes += t[1] && typeof t[1].length === "number" ? t[1].length : 0;
          } else if (typeof t === "string") {
            bytes += t.length;
          } else if (t && typeof t === "object") {
            bytes += JSON.stringify(t).length;
          }
        } catch (_) {}
        const rec = agg.unityMsgs[key] || (agg.unityMsgs[key] = { count: 0, bytes: 0, totalMs: 0 });
        rec.count++;
        rec.bytes += bytes;
        rec.totalMs += ms;
      });
      timed(found.owner, "OnResponse", "__patchmodImportObserverUnityResponse", (self, args) => {
        const reqId = args[0];
        const rec = pendingUnityRequests.get(String(reqId));
        if (!rec) return;
        pendingUnityRequests.delete(String(reqId));
        const payload = args[2];
        let payloadBytes = -1;
        if (typeof payload === "string") payloadBytes = payload.length;
        else if (payload && typeof payload.byteLength === "number") payloadBytes = payload.byteLength;
        else if (payload && typeof payload.length === "number") payloadBytes = payload.length;
        emit({
          type: "unityResponse",
          method: rec.method,
          reqId,
          waitMs: Math.round(perf.now() - rec.at),
          errLen: typeof args[1] === "string" ? args[1].length : 0,
          payloadBytes,
        });
      });
    } catch (_) {}
  }

  // ---- project module hooks ----
  function installProject(exportsObj) {
    try {
      const found = protoScan.findMethodOwner(exportsObj, "loadLastExistingFiles");
      if (!found || !found.owner) {
        try {
          if (api.log) api.log("import-observer", "project host not found, stock behavior");
        } catch (_) {}
        return;
      }
      const proto = found.owner;

      timed(proto, "LoadProject", "__patchmodImportObserverLoadProject", (self, args, ms, ret) => {
        bump(agg.phases, "LoadProject", ms);
        emit({
          type: "phase",
          phase: "LoadProject",
          ms: Math.round(ms * 10) / 10,
          project: args[0] ? pathMod.basename(String(args[0])) : "",
          readOnly: !!(self && self.readOnly),
        });
        progressMarks = {};
        flush("loadProjectEnd");
      });

      // Wrap the progress callback of llf to timestamp the ve->loop transition.
      // loadProject scales llf progress to 0..0.5; ve occupies 0..0.3 of that, loop 0.3..0.5.
      protoScan.wrapOnce(proto, "loadLastExistingFiles", "__patchmodImportObserverLlf", (orig) =>
        function (opts) {
          const t0 = perf.now();
          let veEndAt = null;
          let cb = opts && opts.progressCallback;
          if (typeof cb === "function") {
            const origCb = cb;
            cb = function (p, info) {
              try {
                // llf maps ve() progress onto 0..0.6 of the value it reports
                // to its own callback; the loop then continues 0.6..1.
                if (veEndAt === null && typeof p === "number" && p >= 0.599) {
                  veEndAt = perf.now() - t0;
                }
              } catch (_) {}
              return origCb.apply(this, arguments);
            };
          }
          const callOpts = opts && typeof opts === "object" ? Object.assign({}, opts, { progressCallback: cb }) : opts;
          const finish = (ret) => {
            try {
              const ms = perf.now() - t0;
              bump(agg.phases, "loadLastExistingFiles", ms);
              emit({
                type: "phase",
                phase: "llf",
                ms: Math.round(ms * 10) / 10,
                veMs: veEndAt === null ? -1 : Math.round(veEndAt * 10) / 10,
                loopMs: veEndAt === null ? -1 : Math.round((ms - veEndAt) * 10) / 10,
                readOnly: !!(this && this.readOnly),
              });
            } catch (_) {}
            return ret;
          };
          let ret;
          try {
            ret = orig.call(this, callOpts);
          } catch (e) {
            finish(undefined);
            throw e;
          }
          if (ret && typeof ret.then === "function") {
            return ret.then(
              (v) => finish(v),
              (e) => {
                finish(undefined);
                throw e;
              },
            );
          }
          return finish(ret);
        },
      );

      timed(proto, "loadProject", "__patchmodImportObserverLoadProjectInner", (self, args, ms) => {
        bump(agg.phases, "loadProject", ms);
        emit({ type: "phase", phase: "loadProject", ms: Math.round(ms * 10) / 10 });
      });

      timed(proto, "importFolder", "__patchmodImportObserverImportFolder", (self, args, ms) => {
        bump(agg.phases, "importFolder", ms);
        if (ms > 500) {
          slow({
            type: "slowImportFolder",
            ms: Math.round(ms * 10) / 10,
            path: relOf(self, args[0]),
          });
        }
      });

      timed(proto, "loadLibrary", "__patchmodImportObserverLoadLibrary", (self, args, ms) => {
        bump(agg.phases, "loadLibrary", ms);
        if (ms > slowPhaseMs) {
          slow({
            type: "slowLoadLibrary",
            ms: Math.round(ms * 10) / 10,
            file: args[0] ? pathMod.basename(String(args[0])) : "",
          });
        }
      });

      timed(proto, "_importSingle", "__patchmodImportObserverInner", (self, args, ms, ret) => {
        const ext = extOf(args[0]);
        const rec =
          agg.importByExt[ext] ||
          (agg.importByExt[ext] = {
            count: 0,
            totalMs: 0,
            maxMs: 0,
            innerMs: 0,
            outerMs: 0,
            waitMs: 0,
            slow: 0,
            metaSaves: 0,
          });
        rec.count++;
        rec.innerMs = (rec.innerMs || 0) + ms;
        rec.totalMs += ms;
        if (ms > rec.maxMs) rec.maxMs = ms;
        if (ms > slowImportMs) {
          rec.slow++;
          slow({
            type: "slowImport",
            ms: Math.round(ms * 10) / 10,
            ext,
            path: relOf(self, args[0]),
            fileType: ret && ret.fileType !== undefined ? String(ret.fileType) : "",
            update: !!(args[1] && args[1].update),
          });
        }
      });

      timed(proto, "importSingle", "__patchmodImportObserverOuter", (self, args, ms, ret) => {
        const ext = extOf(args[0]);
        const rec =
          agg.importByExt[ext] ||
          (agg.importByExt[ext] = {
            count: 0,
            totalMs: 0,
            maxMs: 0,
            innerMs: 0,
            outerMs: 0,
            waitMs: 0,
            slow: 0,
            metaSaves: 0,
          });
        rec.outerMs = (rec.outerMs || 0) + ms;
        void ret;
      });

      timed(proto, "CheckCacheUpToDate", "__patchmodImportObserverCheckCache", (self, args, ms) => {
        agg.checkCache.count++;
        agg.checkCache.totalMs += ms;
        if (ms > agg.checkCache.maxMs) agg.checkCache.maxMs = ms;
        if (ms > 50) {
          slow({
            type: "slowCheckCache",
            ms: Math.round(ms * 10) / 10,
            fileId: args[1] && args[1].fileId ? String(args[1].fileId) : "",
          });
        }
      });

      timed(proto, "SaveCacheInfo", "__patchmodImportObserverSaveCache", (self, args, ms) => {
        agg.saveCacheInfo.count++;
        agg.saveCacheInfo.totalMs += ms;
        if (ms > agg.saveCacheInfo.maxMs) agg.saveCacheInfo.maxMs = ms;
        if (ms > 50) {
          slow({
            type: "slowSaveCacheInfo",
            ms: Math.round(ms * 10) / 10,
            fileId: args[1] && args[1].fileId ? String(args[1].fileId) : "",
          });
        }
      });

      timed(proto, "purgeDeletedFiles", "__patchmodImportObserverPurge", (self, args, ms) => {
        bump(agg.phases, "purgeDeletedFiles", ms);
      });

      // SaveProject timing by reason (autoSave/programic/manual/unknown):
      // separates autosave bursts and Build's pre-build save from _OnBuild,
      // and exposes stretches caused by the chunked-save setTimeout yields
      // when the window is unfocused.
      timed(proto, "SaveProject", "__patchmodImportObserverSaveProject", (self, args, ms, ret) => {
        const reason = args[0] === undefined || args[0] === null ? "" : String(args[0]);
        bump(agg.phases, "SaveProject:" + (reason || "unknown"), ms);
        emit({
          type: "saveProject",
          reason,
          ms: Math.round(ms * 10) / 10,
          ret: typeof ret === "number" || typeof ret === "string" ? ret : String(ret),
        });
      });

      // Attribute meta saves to the inner import by snapshotting fs write counts.
      // Wrap the already-timed _importSingle so its handler still runs.
      try {
        const inner = proto._importSingle;
        if (inner && inner.__patchmodOrig && !inner.__patchmodImportObserverMetaAttr) {
          const timedInner = inner;
          const origInner = inner.__patchmodOrig;
          proto._importSingle = function () {
            const before = fsWriteSnap();
            const ext = extOf(arguments[0]);
            const rec =
              agg.importByExt[ext] ||
              (agg.importByExt[ext] = {
                count: 0,
                totalMs: 0,
                maxMs: 0,
                innerMs: 0,
                outerMs: 0,
                waitMs: 0,
                slow: 0,
                metaSaves: 0,
              });
            const apply = (ret) => {
              try {
                const after = fsWriteSnap();
                rec.metaSaves += Math.max(0, (after[".meta"] || 0) - (before[".meta"] || 0));
              } catch (_) {}
              return ret;
            };
            let ret;
            try {
              ret = timedInner.apply(this, arguments);
            } catch (e) {
              apply(undefined);
              throw e;
            }
            if (ret && typeof ret.then === "function") {
              return ret.then(
                (v) => apply(v),
                (e) => {
                  apply(undefined);
                  throw e;
                },
              );
            }
            return apply(ret);
          };
          proto._importSingle.__patchmodBrand = inner.__patchmodBrand;
          proto._importSingle.__patchmodOrig = origInner;
          proto._importSingle.__patchmodImportObserverMetaAttr = true;
        }
      } catch (_) {}

      if (typeof api.mark === "function") api.mark("import-observer");
      emit({ type: "installed", projectModuleId, win: winKind, hrefBase: href.split("?")[0].split("/").pop() });
      try {
        if (api.log) api.log("import-observer", "installed, writing " + outPath);
      } catch (_) {}
    } catch (_) {
      /* fail safe to stock */
    }
  }

  try {
    const noHref = href === "";
    const wantProject = winKind === "editorview" || winKind === "debugView" || noHref;
    const wantMeta = winKind === "editorview" || winKind === "debugView" || noHref;
    const wantUnity = winKind === "editorview" || winKind === "gameview" || noHref;
    if (typeof api.whenModule === "function") {
      if (wantProject) api.whenModule(projectModuleId, installProject, whenTimeoutMs);
      if (wantMeta) api.whenModule(metaModuleId, installMeta, whenTimeoutMs);
      if (wantUnity) api.whenModule(unityModuleId, installUnity, whenTimeoutMs);
    } else if (typeof api.requireModule === "function") {
      if (wantProject) {
        try {
          installProject(api.requireModule(projectModuleId));
        } catch (_) {}
      }
      if (wantMeta) {
        try {
          installMeta(api.requireModule(metaModuleId));
        } catch (_) {}
      }
      if (wantUnity) {
        try {
          installUnity(api.requireModule(unityModuleId));
        } catch (_) {}
      }
    }
  } catch (_) {}

  // ---- Resource timing harvest (CacheServer downloads inside wasm) ----
  try {
    if (opts.resources !== false && typeof performance !== "undefined" && performance && typeof performance.getEntriesByType === "function") {
      const seenRes = new Set();
      const harvest = () => {
        try {
          const entries = performance.getEntriesByType("resource") || [];
          for (const e of entries) {
            const key = e.name + "@" + Math.round(e.startTime);
            if (seenRes.has(key)) continue;
            seenRes.add(key);
            let p = String(e.name || "");
            try {
              const q = p.indexOf("?");
              if (q >= 0) p = p.slice(0, q);
            } catch (_) {}
            emit({
              type: "resource",
              name: p,
              initiator: String(e.initiatorType || ""),
              durMs: Math.round((e.duration || 0) * 10) / 10,
              transfer: typeof e.transferSize === "number" ? e.transferSize : -1,
              size: typeof e.encodedBodySize === "number" ? e.encodedBodySize : -1,
              start: Math.round(e.startTime || 0),
            });
          }
          if (seenRes.size > 5000) seenRes.clear();
        } catch (_) {}
      };
      harvest();
      const rt = setInterval(harvest, 2000);
      if (rt && typeof rt.unref === "function") rt.unref();
    }
  } catch (_) {}

  try {
    scheduleSpans();
  } catch (_) {}
  try {
    const timer = setInterval(() => flush("interval"), flushMs);
    if (timer && typeof timer.unref === "function") timer.unref();
  } catch (_) {}
  void fsWriteSnap;
}
module.exports = importObserver;
