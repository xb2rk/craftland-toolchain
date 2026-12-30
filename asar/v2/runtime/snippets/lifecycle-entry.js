try {
  const __fcFs = require("fs"), __fcPath = require("path"), __fcOs = require("os");
  const __fcFile = __fcPath.join(__fcOs.tmpdir(), "fc12-lifecycle.jsonl");
  const __fcHref = typeof location !== "undefined" ? location.href : "main";
  globalThis.__fcLC = (name, ms, status, extra) => {
    try {
      __fcFs.appendFileSync(__fcFile, JSON.stringify({
        ts: new Date().toISOString(),
        perf: Math.round(performance.now() * 10) / 10,
        phase: "lifecycle",
        name,
        ms: ms == null ? null : Math.round(ms * 10) / 10,
        status: status || "",
        entry: __fcHref,
        extra: extra || ""
      }) + String.fromCharCode(10));
    } catch {}
  };
  globalThis.__fcImpAcc = {};
  globalThis.__fcImpAdd = (ext, ms) => {
    const a = globalThis.__fcImpAcc[ext] || (globalThis.__fcImpAcc[ext] = { n: 0, sum: 0, max: 0 });
    a.n++;
    a.sum += ms;
    if (ms > a.max) a.max = ms;
  };
  globalThis.__fcImpFlush = (tag) => {
    for (const ext of Object.keys(globalThis.__fcImpAcc)) {
      const a = globalThis.__fcImpAcc[ext];
      globalThis.__fcLC("import-agg:" + ext, a.sum, tag, "n=" + a.n + " max=" + Math.round(a.max));
    }
    globalThis.__fcImpAcc = {};
  };
  globalThis.__fcLC("entry-init", null, "");
} catch {}
