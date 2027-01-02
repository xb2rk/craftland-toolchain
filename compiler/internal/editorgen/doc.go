// Package editorgen regenerates the editorGen snapshot
// (EditorGenLib.fcc + EditorGenSymbol.json) headlessly
// from on-disk project inputs, mirroring the stock editor's
// editorLibGenerator (see docs/EDITOR-FLOW-MAP.md §7.1):
// ProjectSettings ECA*.asset settings, the builtin ECA
// description (description.ecad), label overrides, and
// project .fcc custom-type registrations.
//
// Slice 1 scope: custom enums/components/events/tuples
// and EDITOR_GEN_ aliases synthesized during type
// translation, for the root package only. Slice 2 adds
// ECAD declare graphs parsed directly from .eca sources
// (variables/graphData/fna blocks — the same signature
// stock derives during ECA->FC conversion). Slice 3 adds
// resource registration (Res graph + ERes*/EResKey* enums
// from ResourceRegisteration.asset): enum IDs and the Res
// graph ID are Math.random per editor process in stock,
// so those fields are semantically equivalent, never
// byte-exact; sprite atlas segments and UI widget ids
// follow editor-session cache state (see diff_test.go) —
// a never-opened project has no Cache/Atlas, so its
// generated sprite values stay unpacked (names exact,
// values differ from stock-packed projects).
// Slice 4 adds special enum sections (economy shops/money,
// tags, workflow phases, physical/visibility layers, data
// tables, AC states) and per-package library files
// (Libraries/*.library in official-package order, ECAD
// graphs read from the library zips), each file with its
// own FileSpace in the symbol document. Slice 5 adds
// package additional descriptions (stock
// GenerateFromECAD: Cache/<pkg>/description.ecad merged
// over the builtin model — events, enums/tuples/
// components, lonely partials); synthetic-pinned only,
// no sampled library zip carries one yet.
//
// Stock inputs that are not project files (the builtin
// description.ecad and the Config subsets) are vendored
// under assets/ and embedded: explicit Options paths win,
// derivation from an explicit description wins next, the
// embedded copies are the fallback, so generation works
// with no Studio install and no asar extract.
//
// The package is a pure function of its inputs (no IO
// beyond file reads in Generate via Options paths); the
// compiler still treats a Studio-generated snapshot as
// the default — generated output is for headless/CI use
// on projects that were never opened in the editor.
// backend.LoadInputs consumes it generate-if-missing:
// on-disk snapshot wins, otherwise (real-shaped project,
// no EditorSHA pin, not opted out) the tier is generated
// in memory from the same single-read snapshot files.
//
// GrammarFactsJSON exports the spelling/classification
// surface (lexer tables, description types/events,
// primitives, wrap-set, platforms) as one pinned JSON
// document for the formatter to consume byte-exact.
package editorgen
