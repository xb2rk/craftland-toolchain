// warn-off: external replacement for the static warn-off spec.
// Stock static spec replaced, in the common~E and gameview copies of
// module 93161:
//   console.warn("Send UpdateResourceByData to Unity", e.name, e.uuid, e.type, e.data?.substring(0, 64)) -> void 0
// Console-level filter: drop calls whose first argument is exactly that
// string, and also drop the FE-rewrapped form ("WARNING:", <exact
// string>, ...) produced after the FE logger captures this wrapper as
// its passthrough. One global filter covers every copy.
"use strict";
const WARN_TEXT = "Send UpdateResourceByData to Unity";
function warnOff(api) {
    if (!api || api.ctx !== "renderer")
        return;
    if (typeof api.has === "function" && api.has("warn-off"))
        return;
    const origWarn = (api.origConsole && api.origConsole.warn) || console.warn;
    if (typeof origWarn !== "function")
        return;
    if (origWarn.__patchmodWarnOff) {
        if (typeof api.mark === "function")
            api.mark("warn-off");
        return;
    }
    const wrapped = function (...args) {
        if (args[0] === WARN_TEXT)
            return undefined;
        if (args[0] === "WARNING:" && args[1] === WARN_TEXT)
            return undefined;
        return origWarn.apply(this, args);
    };
    wrapped.__patchmodWarnOff = true;
    wrapped.__patchmodOrig = origWarn;
    console.warn = wrapped;
    if (typeof api.mark === "function")
        api.mark("warn-off");
}
module.exports = warnOff;
