"use strict";
// startup-cache: external replacement for the startup-cache static
// spec. Stock createScheme registers an app:// protocol handler that
// reads install files from disk on every request. This module registers
// a wrapProtocol wrapper instead; the loader-protocol-hook static spec
// routes handler registration through api.wrapProtocol when the loader
// is present (identity otherwise).
//
// Scope discipline (ADR-004 lesson, applied to the correct server):
// caches ONLY the app:// install protocol, whose files are shipped with
// Studio and immutable per install. Never reuse for the per-project
// cache-server (CacheServerUrl).
//
// Path resolution mirrors stock createScheme: default root is the
// app.asar directory; LocalData root applies when the pathname contains
// 'StreamingAssets/webgl'. Responses are cloned before caching (body is
// single-consumption) and only status 200 bodies under 8 MiB are
// retained.
//
// Fail-safe: any error delegates to the stock handler. Idempotent via
// api.has/mark.

function startupCache(api: PatchmodApi): void {
  if (!api || api.ctx !== "main") return;
  if (typeof api.has === "function" && api.has("startup-cache")) return;
  if (typeof api.onProtocolWrap !== "function") return;
  const log = (msg: string): void => {
    try {
      if (api.log) api.log("startup-cache", msg);
    } catch (_) {}
  };
  const MAX_BYTES = 8 * 1024 * 1024;
  const MAX_ENTRIES = 4096;
  const cache = new Map<string, { status: number; headers: any; body: Buffer }>();

  function candidatePaths(pathname: string): string[] {
    const pathMod = api.path || require("path");
    const out: string[] = [];
    if (typeof api.resourcesPath === "string" && api.resourcesPath) {
      out.push(pathMod.join(api.resourcesPath, "app.asar", pathname));
    }
    if (
      pathname.includes("StreamingAssets/webgl") &&
      typeof api.localDataDir === "string" &&
      api.localDataDir
    ) {
      out.push(pathMod.join(api.localDataDir, pathname));
    }
    return out;
  }

  function cacheKeyFor(pathname: string): string {
    const fs = api.fs || require("fs");
    if (!fs || typeof fs.statSync !== "function") return "";
    for (const cand of candidatePaths(pathname)) {
      try {
        const st = fs.statSync(cand);
        if (st) return cand + "|" + st.size + "|" + st.mtimeMs;
      } catch (_) {}
    }
    return "";
  }

  api.onProtocolWrap((handler: any) => async (request: any): Promise<any> => {
    try {
      if (request && request.method && request.method !== "GET") return handler(request);
      let pathname = "";
      try {
        pathname = decodeURI(new URL(request.url).pathname);
      } catch (_) {
        return handler(request);
      }
      const key = cacheKeyFor(pathname);
      if (key) {
        const hit = cache.get(key);
        if (hit) return new Response(hit.body as any, { status: hit.status, headers: hit.headers });
      }
      const resp = await handler(request);
      if (!resp || !key) return resp;
      try {
        if (resp.status === 200 && typeof resp.clone === "function") {
          const bytes = Buffer.from(await resp.clone().arrayBuffer());
          if (bytes.length < MAX_BYTES) {
            if (cache.size > MAX_ENTRIES) cache.clear();
            cache.set(key, { status: resp.status, headers: resp.headers, body: bytes });
          }
        }
      } catch (_) {}
      return resp;
    } catch (_) {
      return handler(request);
    }
  });
  if (typeof api.mark === "function") api.mark("startup-cache");
  log("app protocol cache wrapper registered");
}

export = startupCache;
