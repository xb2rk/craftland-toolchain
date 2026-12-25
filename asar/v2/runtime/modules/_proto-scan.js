"use strict";
function candidates(exportsObj) {
    const out = [];
    const seen = new Set();
    const push = (v) => {
        if (v === null || (typeof v !== "object" && typeof v !== "function"))
            return;
        if (seen.has(v))
            return;
        seen.add(v);
        out.push(v);
    };
    push(exportsObj);
    try {
        push(exportsObj.default);
    }
    catch (_) { }
    let keys = [];
    try {
        keys = Object.keys(exportsObj);
    }
    catch (_) {
        return out;
    }
    for (const k of keys) {
        let v;
        try {
            v = exportsObj[k];
        }
        catch (_) {
            continue;
        }
        push(v);
        try {
            push(v && v.default);
        }
        catch (_) { }
    }
    return out;
}
function findMethodOwner(exportsObj, methodName) {
    for (const cand of candidates(exportsObj)) {
        try {
            if (typeof cand === "function" &&
                cand.prototype &&
                typeof cand.prototype[methodName] === "function") {
                return { owner: cand.prototype, ctor: cand };
            }
        }
        catch (_) { }
    }
    for (const cand of candidates(exportsObj)) {
        try {
            if (typeof cand === "object" && typeof cand[methodName] === "function") {
                return { owner: cand, ctor: null };
            }
        }
        catch (_) { }
    }
    return null;
}
function wrapOnce(owner, methodName, brand, makeWrapper) {
    const orig = owner[methodName];
    if (typeof orig !== "function")
        return false;
    if (orig.__patchmodBrand === brand)
        return false;
    const wrapped = makeWrapper(orig);
    if (typeof wrapped !== "function")
        return false;
    wrapped.__patchmodBrand = brand;
    wrapped.__patchmodOrig = orig;
    owner[methodName] = wrapped;
    return true;
}
module.exports = { candidates, findMethodOwner, wrapOnce };
