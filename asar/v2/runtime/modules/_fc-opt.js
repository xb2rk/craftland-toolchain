"use strict";
// _fc-opt: shared fingerprint helpers for patchmod runtime modules.
// Synced verbatim like _proto-scan; loaded only via relative require
// from sibling modules. Not a manifest module.
function stampOf(fs, p) {
    try {
        const s = fs.statSync(p, { bigint: true });
        if (!s || typeof s.isFile !== "function" || !s.isFile())
            return null;
        if (s.mtimeNs === undefined || s.ctimeNs === undefined)
            return null;
        return (String(s.dev) +
            "/" +
            String(s.ino) +
            "/" +
            String(s.size) +
            "/" +
            String(s.mtimeNs) +
            "/" +
            String(s.ctimeNs));
    }
    catch (_) {
        return null;
    }
}
function statNums(fs, p) {
    // Throw-through on purpose: callers (cache-uptodate) rely on the
    // original statSync exception propagating to their wrapper catch,
    // which also preserves the single-stat call pattern on throw.
    const s = fs.statSync(p, { bigint: true });
    if (!s || (typeof s.isFile === "function" && !s.isFile()))
        return null;
    return s;
}
function sha256Hex(data) {
    return require("crypto").createHash("sha256").update(data).digest("hex");
}
module.exports = { stampOf, statNums, sha256Hex };
