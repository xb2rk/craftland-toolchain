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
  globalThis.__fcLC("entry-init", null, "");
} catch {}
