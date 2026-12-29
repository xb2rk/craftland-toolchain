# Stock probes — Phase A (2026-12-27)

Method: each snippet is a minimal project under
`%LOCALAPPDATA%\Temp\opencode\probes\<name>\` (outside Git) with
`Assets/Probe.fcg|fcc` (plus `Defs.fcc` where noted) and a copied
PVZ `Temp/UGCLanguage/editorGen`. Compiled with the installed
stock binary:

```
%LOCALAPPDATA%\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release\fccompile.exe
(`${LOCALAPPDATA}` token; see `docs/REFERENCE-INDEX.json` `compiler.release`)
```

(cwd = probe root; `fccompile -i ./Assets`; stock 1.14.1 per
`docs/REFERENCE-INDEX.json` `compiler.release`.) Every snippet
starts with `import "StdLibrary.fcc" as StdLibrary` — stock
rejects a file whose first token is `graph` ("mismatched input
'graph' expecting 'import'"), matching real corpus convention.
Accept = exit 0. Parse-reject errors quote the stock message.

| Probe | Snippet essence | Stock | Parser decision taken |
|---|---|---|---|
| control_valid | graph+func, `List<int>` var, if/return | exit 0 | sanity baseline |
| control_invalid | `func F( {` | exit 1, parse error at `{` | sanity baseline |
| event_chain3 | `event A.B.C(x int) {}` | exit 1, `mismatched input '.' expecting '('` at 2nd dot | **Tighten**: max one dot (V1 `eventListenHeaderDecl`) |
| trailing_comma_params | `func F(a int, b string,)` | exit 1, `)` where param expected | **Tighten params** (decl + anon + event). Call args keep trailing comma (different production, GRAMMAR §12.5) |
| same_line_decorator | `[platform_client] graph G {}` one line | exit 1, `no viable alternative at input 'graph'` | Decorators require EOS after `]` in all contexts |
| bridging_same_line | `[bridging] component Bridge {}` one line | exit 1 at `component` | same as above |
| accept_define_same_line | `[accept entity<Player>] define …` one line | exit 1 at `define` | same as above |
| element_enum_same_line | `[element int] enum E {}` one line | exit 1 at `enum` | same as above |
| field_decorator_same_line | `[readonly] x int` in component | exit 1 at `x` | same as above (field decorators too) |
| tuple_same_line | `tuple T { x int y int }` one line | exit 1 at `y` | Fields require EOS separator (strict `eos()` in tuple/component/graph/declare loops) |
| enum_same_line | `enum E { A, B }` one line | exit 1, `rule eos failed predicate closingBracket` | Enum members require EOS (strict `eos()` in enumStmtDecl) |
| switch_tuple_subject | `switch Point{x = 1} { case 1: }` with `Defs.fcc` imported as `./Defs.fcc` | **exit 0** (warning only: cannot compare Point with int) | **Accept**: try tuple reading first, fall back to subject+block (speculative reparse in `switchStmt`) |
| return_anon | `return func() {}` | exit 1, `no viable alternative at input 'func'` | Already rejected by v2.5 parser (anon funcs only in RHS slots) — no change |
| gt_newline_cond | `if a >\n0 {}` | exit 1, `no viable alternative at input '>\n'` | Already matches: `>` is EOS-capable, `<` is not (V1 MODE1 asymmetry confirmed in stock) |

Notes:
- The extension directory at
  `~/.vscode/extensions/craftlandstudio.ffugclanguage-1.12.1`
  exists on this machine while `docs/REFERENCE-INDEX.json` pins
  `…-1.12.0` — registry drift to reconcile separately; probes
  used the release binary above, not the extension bundle.
- GRAMMAR §4.1/§4.5 same-line examples are formatter-normalized
  display forms; stock `fccompile` rejects them. Corpus files
  (900) use newline-separated forms, consistent with stock.
