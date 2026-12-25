# Fact: stock type/prop ID allocator (mini)

- Stock: `fccompile_external.exe` (PE x86_64 Go, sha256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`).
- REA/Ghidra (2026-06): `fcg_parser/src.LoadSymbolFile` (CompileHelper.go:16, @0x843720) reads `UIDSeed` -> `DAT_00f384c8`; clamps to floor `DAT_00f384c0` (`if seed < floor: seed=floor`); stores `DAT_00f384d0=DAT_00f384c8`.
- REA/Ghidra: `fcg_parser/src.(*FCBaseCompiler).GenCustomUID()` (FCBaseCompiler.go:72, @0x869c00) decompiles to: `DAT_00f384c8 = DAT_00f384c8 + 1; return DAT_00f384c8;` (global monotonic sequential counter). `FCPrecompiler.GenCustomUID` references same global.
- Observed mini oracle (EditorGenSymbol.json UIDSeed=100017): stock allocated MyInt(alias)=100484, Widget(component)=100531, Value(prop)=100532, Label(prop)=100533. Sequential +1 per allocated ID, but starting point is post-symbol-load counter (not UIDSeed directly) because LoadSymbolFile/symbol processing advances counter.
- Implication for v2: hash IDs (DEBT-M4B-010) are deterministic but not stock-runtime-identical. Stock-compat requires sequential GenCustomUID-style allocator initialized from post-load counter; base-counter derivation from EditorGenSymbol.json load must be confirmed/implemented.

## GenCustomUID call sites (REA xrefs to DAT_00f384c8 / function names)
- AliasCompilerHelper.GetAlias / _MergeAlias (alias type IDs)
- GlobalEntityHeaderDeclHeaderDecl
- FCCompiler.EnterDefineFuncPointType
- FCCompiler.EnterDefineEnumHeader
- FCCompiler.EnterDefineTuple
- FCCompiler.EnterComponentDecl
- FCCompiler.EnterFieldDecl
- FCCompiler.EnterEventHeaderDecl
- FCCompiler.GenCustomUID / FCPrecompiler.GenCustomUID
- main.GenPreCompileAssembly
- LoadSymbolFile (init seed from UIDSeed; clamp to floor)

Observation: only type/prop/decl sites visible by name; no graph-func/local name found, but 46-ID gap between MyInt(100484) and Widget(100531) in mini oracle indicates additional GenCustomUID allocations occur during graph compilation (order/file-discovery dependent). Full port requires mapping all DAT_00f384c8 increment sites.

## Live stock cases (same oracle, 2026-06)
- alias_comp (Alias.fcc+Comp.fcc only): MyInt=100416, Widget=100515, Value=100516, Label=100517.
- all (Alias.fcc+Comp.fcc+Lib.fcg+Main.fcg+Uses.fcg): MyInt=100484, Widget=100531, Value=100532, Label=100533.
- Delta shows graph compilation consumes GenCustomUID IDs globally (order-dependent). Full byte parity requires porting all graph/node GenCustomUID sites in stock order.
