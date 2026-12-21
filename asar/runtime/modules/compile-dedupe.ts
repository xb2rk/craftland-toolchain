// compile-dedupe (v2 loader prototype): coalesce + memoize editor compile calls.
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

function findHostClass(exportsObj: any): any {
  if (!exportsObj || (typeof exportsObj !== "object" && typeof exportsObj !== "function"))
    return null;
  const candidates: any[] = [];
  try {
    candidates.push(exportsObj.default);
  } catch (_) {}
  try {
    for (const k of Object.keys(exportsObj)) candidates.push(exportsObj[k]);
  } catch (_) {}
  for (const c of candidates) {
    if (typeof c !== "function") continue;
    const proto = c.prototype;
    if (proto && typeof proto.CallCompiler === "function") return c;
  }
  return null;
}

function isSuccessResult(res: any, successValues: any): boolean {
  if (res instanceof Error) return false;
  if (Array.isArray(successValues) && successValues.length) return successValues.indexOf(res) >= 0;
  return res === null;
}

function defaultKey(self: any, api: any): string | null {
  try {
    const fs = api && api.fs;
    const path = api && api.path;
    if (!fs || !path || !self || !self.editorGenPath) return null;
    const entries = fs.readdirSync(self.editorGenPath);
    const parts: string[] = [];
    for (const e of entries) {
      const low = String(e).toLowerCase();
      if (low.endsWith(".fcc") || low === "editor" + "gensymbol.json") {
        const st = fs.statSync(path.join(self.editorGenPath, e));
        parts.push(e + ":" + st.size + ":" + Math.round(st.mtimeMs));
      }
    }
    parts.sort();
    return parts.join(";");
  } catch (_) {
    return null;
  }
}

function compileDedupe(api: PatchmodApi): void {
  if (!api || api.ctx !== "renderer") return;
  if (typeof api.has === "function" && api.has("compile-dedupe")) return;
  let opts: any = {};
  try {
    const ms = (api.manifest && api.manifest.modules) || [];
    for (const m of ms) {
      if (m && m.id === "compile-dedupe") {
        opts = m.options || {};
        break;
      }
    }
  } catch (_) {}
  const hostModuleId = typeof opts.hostModuleId === "number" ? opts.hostModuleId : 26194;
  const diModuleId = typeof opts.diModuleId === "number" ? opts.diModuleId : 32492;
  const tokenModuleId = typeof opts.tokenModuleId === "number" ? opts.tokenModuleId : 95228;
  const tokenFactoryModuleId =
    typeof opts.tokenFactoryModuleId === "number" ? opts.tokenFactoryModuleId : 71727;
  const tokenName =
    typeof opts.tokenName === "string" ? opts.tokenName : "reserved.mod.ugclanguage";
  const whenTimeoutMs = typeof opts.whenTimeoutMs === "number" ? opts.whenTimeoutMs : 8000;
  const successValues = Array.isArray(opts.successValues) ? opts.successValues : null;

  let dlogPath: string | null = null;
  let dlogFileLines = 0;
  function dlog(msg: string): void {
    try {
      if (api.log) api.log("compile-dedupe", msg);
    } catch (_) {}
    try {
      if (dlogFileLines >= 1000) return;
      const fs2 = api.fs || require("fs");
      const path2 = api.path || require("path");
      const os2 = require("os");
      if (!dlogPath) dlogPath = path2.join(os2.tmpdir(), "fc-compile-dedupe.log");
      fs2.appendFileSync(dlogPath, new Date().toISOString() + " " + msg + "\n");
      dlogFileLines++;
    } catch (_) {}
  }

  let armLogged = false;
  let firedLogged = false;
  let installLogged = false;
  let initLogged = false;
  let lastTimingMsg = "";
  let lastTimingLogAt = 0;
  function logTiming(ms: number, failed?: boolean): void {
    const msg = "GenerateEditorLib took " + ms + "ms" + (failed ? " FAILED" : " ok");
    const nowMs = Date.now();
    if (msg === lastTimingMsg && nowMs - lastTimingLogAt < 5000) return;
    lastTimingMsg = msg;
    lastTimingLogAt = nowMs;
    dlog(msg);
  }
  let installed = false;
  let diArmed = false;

  function hasFactory(id: number): boolean {
    try {
      if (api.wr && api.wr.m) return !!api.wr.m[id];
    } catch (_) {}
    return true;
  }
  function safeRequire(id: number): any {
    if (!hasFactory(id)) return null;
    return api.requireModule!(id);
  }
  function installOnProto(proto: any, via: string): boolean {
    try {
      if (!proto || typeof proto.CallCompiler !== "function") return false;
      if (proto.CallCompiler.__patchmodDedupe) {
        installed = true;
        return true;
      }
      const origCall = proto.CallCompiler;
      const origGen =
        typeof proto.GenerateEditorLib === "function" ? proto.GenerateEditorLib : null;
      let inflight: { key: string; promise: Promise<any> } | null = null;
      let lastGood: { key: string; result: any } | null = null;
      let regenP: Promise<any> | null = null;
      if (origGen) {
        proto.GenerateEditorLib = function (this: any, ...args: any[]): any {
          const t0 = Date.now();
          const p = origGen.apply(this, args);
          if (p && typeof p.then === "function") {
            regenP = p;
            const clear = (): void => {
              if (regenP === p) regenP = null;
            };
            p.then(clear, clear);
            p.then(
              () => {
                logTiming(Date.now() - t0);
              },
              () => {
                logTiming(Date.now() - t0, true);
              },
            );
          }
          return p;
        };
      }
      proto.CallCompiler = async function (this: any, ...args: any[]): Promise<any> {
        const self = this;
        if (regenP) {
          try {
            await regenP;
          } catch (_) {}
        }
        const childOptions = args[2];
        const kind = childOptions?.env?.FCC_BUILD_KIND;
        const project = childOptions?.cwd?.split(/[\\/]/).filter(Boolean).pop()?.toLowerCase();
        const strictPreview =
          kind === "preview" &&
          childOptions?.env?.FCC_PHASE310_ONLY === "1" &&
          (project === "plantsvszombiesfcc" || project === "digapet");
        if (
          kind === "publish" ||
          kind === "build" ||
          strictPreview ||
          (Array.isArray(args[1]) && args[1].includes("-c"))
        ) {
          lastGood = null;
          return origCall.apply(self, args);
        }
        let key: string | null = null;
        try {
          key = typeof opts.keyFn === "function" ? opts.keyFn(self, api) : defaultKey(self, api);
        } catch (_) {
          key = null;
        }
        if (key !== null) {
          if (inflight && inflight.key === key) return inflight.promise;
          if (lastGood && lastGood.key === key) return lastGood.result;
        }
        const raw = origCall.apply(self, args);
        const heartbeatMs =
          typeof opts.heartbeatMs === "number" && opts.heartbeatMs > 0 ? opts.heartbeatMs : 10000;
        let hbTimer: any = null;
        const hbStart = Date.now();
        if (heartbeatMs > 0 && typeof setInterval === "function") {
          hbTimer = setInterval(() => {
            try {
              console.log(
                "[patchmod] compile-dedupe: compiling... " +
                  Math.round((Date.now() - hbStart) / 1000) +
                  "s",
              );
            } catch (_) {}
          }, heartbeatMs);
          if (hbTimer && typeof hbTimer.unref === "function") hbTimer.unref();
        }
        const tracked = (async (): Promise<any> => {
          try {
            const res = await raw;
            if (isSuccessResult(res, successValues) && key !== null)
              lastGood = { key, result: res };
            return res;
          } finally {
            if (hbTimer) clearInterval(hbTimer);
          }
        })();
        if (key !== null) inflight = { key, promise: tracked };
        try {
          return await tracked;
        } finally {
          if (inflight && inflight.promise === tracked) inflight = null;
        }
      };
      proto.CallCompiler.__patchmodDedupe = true;
      installed = true;
      if (typeof api.mark === "function") api.mark("compile-dedupe");
      if (!installLogged) {
        installLogged = true;
        dlog("installed via=" + via + " hostModule=" + hostModuleId);
      }
      return true;
    } catch (_) {
      return false;
    }
  }
  function installFromInstance(inst: any): boolean {
    try {
      if (!inst || (typeof inst !== "object" && typeof inst !== "function")) return false;
      return installOnProto(Object.getPrototypeOf(inst), "di-instance");
    } catch (_) {
      return false;
    }
  }
  function installFromExports(exp: any): boolean {
    const HostClass = findHostClass(exp);
    if (!HostClass) return false;
    return installOnProto(HostClass.prototype, "exports-scan");
  }

  let retryTimer: any = null;
  function startInstallRetry(): void {
    if (installed || retryTimer) return;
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
            } catch (_) {}
          }
          if (installed) {
            clearInterval(retryTimer);
            retryTimer = null;
            return;
          }
          if (tries >= 120) {
            clearInterval(retryTimer);
            retryTimer = null;
            if (api.log) dlog("install retry exhausted (60s), staying unpatched");
          }
        } catch (_) {}
      }, 500);
      if (retryTimer && typeof retryTimer.unref === "function") retryTimer.unref();
    } catch (_) {}
  }

  function tryDI(): boolean {
    if (installed || diArmed) return true;
    let container: any = null;
    let token: any = null;
    try {
      const diExp = safeRequire(diModuleId);
      container = diExp && diExp.V;
    } catch (_) {
      return false;
    }
    if (!container || typeof container.Get !== "function") return false;
    try {
      const tokExp = safeRequire(tokenModuleId);
      token = tokExp && tokExp.j_;
    } catch (_) {}
    if (token === undefined || token === null) {
      try {
        const fExp = safeRequire(tokenFactoryModuleId);
        if (fExp && typeof fExp.f === "function") token = fExp.f(tokenName);
      } catch (_) {}
    }
    if (token === undefined || token === null) return false;
    try {
      if (installFromInstance(container.Get(token))) return true;
    } catch (_) {}
    try {
      const reg = container.OnRegistered;
      if (reg && typeof reg.Listen === "function") {
        diArmed = true;
        if (!armLogged) {
          armLogged = true;
          dlog("DI armed (OnRegistered), waiting for ugclanguage registration");
        }
        reg.Listen((tok: any) => {
          try {
            if (tok !== undefined && tok !== null && tok !== token) {
              try {
                if (String(tok) !== String(token)) return;
              } catch (_) {
                return;
              }
            }
            if (!firedLogged) {
              firedLogged = true;
              dlog("DI OnRegistered fired for ugclanguage token");
            }
            if (!installFromInstance(container.Get(token)) && !installed) {
              if (api.log) dlog("DI install attempt failed; will retry");
              startInstallRetry();
            }
          } catch (_) {
            try {
              startInstallRetry();
            } catch (_) {}
          }
        });
        return true;
      }
    } catch (_) {
      diArmed = false;
    }
    return false;
  }
  function scheduleExports(): void {
    if (typeof api.whenModule !== "function") return;
    try {
      api.whenModule(
        hostModuleId,
        (exp: any) => {
          if (installed || diArmed) return;
          if (tryDI()) return;
          installFromExports(exp);
        },
        whenTimeoutMs,
      );
    } catch (_) {}
  }

  let done = false;
  try {
    done = tryDI();
  } catch (_) {}
  if (!installed) {
    if (!initLogged) {
      initLogged = true;
      dlog("initial install attempt did not patch host (done=" + done + "); retrying");
    }
    try {
      installFromExports(safeRequire(hostModuleId));
    } catch (_) {}
    if (!installed) {
      scheduleExports();
      startInstallRetry();
    }
  }
}

export = compileDedupe;
