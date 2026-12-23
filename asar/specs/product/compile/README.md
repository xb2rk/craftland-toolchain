# product/compile — compile-path specs (Tier 1: publish safety)

Specs here touch `CompileInternal`, `GenerateEditorLib`, or the compiler
spawn env. They are the only static specs allowed near the compile path,
and they follow one rule: **Publish/Build behavior stays stock-most**.
Anything that changes compile semantics per build mode must branch on
the `fcMode` value threaded by `publish-route`.

## Specs

| Spec                    | Default | Purpose                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ----------------------- | ------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `publish-route`         | active  | Owns the whole publish-label chain: computes `fcBuildMode` (publish/build/preview) in chunk:2650, threads `fcMode` through Export → CompileForBuild → runCompile → runCompileInternal → CompileInternal, threads it into `GenerateEditorLib(fcMode)`, and forwards it as `FCC_BUILD_KIND` in the spawn env. The slot wrapper routes publish/build to stock-direct only when this label arrives; `crafttool install`/`verify` fail closed when the active selection lacks this spec. |
| `editorgen-stable-ids`  | active  | Deterministic EditorGen resource IDs for preview/editor/contextless compiles (required for L3 hits across regens). **Mode-gated off for publish/build** so published builds keep stock EditorGen generation. Depends on `publish-route` for the `fcMode` parameter.                                                                                                                                                                                                                 |
| `ui-save-compile-guard` | opt-in  | Skips the save-triggered auto-compile when no dirty file can affect EditorGen/scripts. ⚠️ Same hazard family as the retired `ui-compile-signature-skip` (skipped compiles can pair a fresh EditorGen epoch with stale outputs). Do not enable by default without EditorGen-consistency evidence and a Studio T3 pass.                                                                                                                                                               |

## Retired from this area

- `zz-release-route` → merged into `publish-route` (see `retired/`).
- `ui-compile-signature-skip` → retired after live HUD breakage; deny-listed.
- `sig-probe` → retired with it.

## Changing anything here

Replacements in this group interact at anchor level (e.g. `publish-route`
builds on `ui-fc-killswitch`'s CompileInternal guard). Keep
`dependsOn` accurate, rebuild a candidate against the real stock asar
(anchor/dupscan/signature gates are strict in `install.ps1`), and run
the Studio T3 checklist (Preview → emitter, Build/Publish →
stock-direct telemetry, Run Game smoke) before shipping.
