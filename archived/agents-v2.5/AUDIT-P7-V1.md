# P7 Audit — V1/V2 -> v2.5 (emit + assembly + validate + parity)

Date: 2026-04-06  
Scope: audit only (no full P7 implementation). Goal is to make P7 doable "all at once" by inventory/category, not by diff-check patching.

## 0. Current v2.5 state (evidence)

- Pipeline wired: `session.Compile` = parse -> sema -> lower -> `emit.Emit` -> `validate.Validate` -> `assembly.Assemble` (`compiler-v2.5/internal/session/session.go`).
- Wire codec exists: `compiler-v2.5/internal/wire/*` (schema-driven encode/decode, field constants, helpers).
- Emit is a **vertical slice / placeholder** (`compiler-v2.5/internal/emit/emit.go`):
  - real-ish: graph name + declare flag (f6), func def caller type 1011, return `Invoke ProcessCtlReturn` opcode 1006, basic literal values (int/float/string/bool/nil/color), minimal struct walk.
  - fake/placeholder/wrong-for-OB56: most stmt/expr names (`var/assign/if/for/...`, `member/index/binary...`) are not stock opcodes/layouts; IDs/positions/params/defparams/return type IDs/target IDs/roles mostly missing.
- Harness exists: `compiler-v2.5/internal/oracle/stock_test.go` runs stock `fccompile.exe` and v2.5 on same `Assets/` + `editorGen`; logs diags.
- Observed (this session): PVZFCC/fish-it produced graphs/blobs with 0 emit diagnostics after color-literal support, but field-level fixture diff still mismatches stock (graph f1/f6 present now f6 only; func missing f9 return type, f1 pos format differs; no defparam/param IDs; call/assign/if/for not stock-shaped). So "0 diag" != parity.

## 1. What V1 actually owns (P7 inventory source)

V1 splits P7 into semantic binding/lowering + wire emit/assembly/validation:

### A. Bind/lowering (semantic -> wire-shaped IR/messages)
- `archived/compiler-v1/internal/bind/opcodes.go` — opcode/ret constants (`OpDefLocalVar=2004`, `OpSet/GetLocalVarByIndex`, `OpSet/GetSelfGraphProperty`, control 1001/1002/1004/1005/1006/1007/1020, calls 1012/1013/1014/1015/55/56, `OpCodeBlock=1011`, etc.).
- `archived/compiler-v1/internal/bind/graphfile.go` — graph/rule/function/field/param/local/assignment/indexed write binding+lowering shape; graph fields `ID/Name/declare(6)`, func def shape (`f1 pos, f2 name, f3=1011, f4 params list, f5 body, f8 DefParamInfos, f9 returnType/-1`), rule wrapper.
- `archived/compiler-v1/internal/bind/emit_lower.go` — lowers func params/defparam infos, operands, calls, function values, enum/type literals.
- `archived/compiler-v1/internal/bind/body_ir.go` — statement binding/lowering (`DefLocalVar`, assign forms, return, anon func, output commit).
- `archived/compiler-v1/internal/bind/control.go` — if/while/for/for-range/break/continue lowering, branch/codeblock structure.
- `archived/compiler-v1/internal/bind/operators.go` — unary/binary/compare/arithmetic op lowering.
- `archived/compiler-v1/internal/bind/collection_ir.go` — list/map/index read/write, indexed update, collection literals.
- `archived/compiler-v1/internal/bind/vector_expr.go` — vector ctor/get/set/binary lowering.
- `archived/compiler-v1/internal/bind/tuple_*.go` / `tuple_fields.go` — tuple type/value/layout.
- `archived/compiler-v1/internal/bind/project_calls.go`, `builtin_bind.go`, `binding_*.go`, `resource.go`, `listeners.go`, `replication.go`, `editor_graphs.go`, `entity_return.go`, `type_model.go`, `typid.go`, `types.go`, `source_types.go` — call target resolution, builtin/project graph calls, resources, events/rules, property/component/type IDs.
- `archived/compiler-v1/internal/bind/assembly.go` (bind side) + `emit/assembly.go` (emit side) cooperate on assembly graph/index.

### B. Emit/assembly/manifest/validate (wire bytes + bundle)
- `archived/compiler-v1/internal/emit/assembly.go` — builds Assembly (`.fccb`) messages (UgcType/EnumType/TypeProp/TypeComp/CustomEvent), tuple assembly, type operands.
- `archived/compiler-v1/internal/emit/bundle.go` — full bundle generation: bindings, graph bind/lower, assembly encode, dependency rows, manifest, graph cache/L2, diagnostics.
- `archived/compiler-v1/internal/emit/files.go` — materialize output files (`*.fccb`, graph blobs, `ScriptManifest.json`), pre-write validation.
- `archived/compiler-v1/internal/emit/validate.go` (+ compiler/compwire validation) — structural/link/row validation.
- `archived/compiler-v1/internal/emit/dependency.go`, `links.go`, `editorlink.go`, `tuple.go`, `profile.go`, `aliases.go` — dependency/index/link/tuple/profile support.
- `archived/compiler-v1/internal/compwire/*` — wire schema codec/helpers (`Caller/FuncVal/VarValue*`, field numbers, encode/decode, unwrap/wrap).
- `archived/compiler-v1/internal/compiler/*` — pipeline, disk cache, graph cache, backend tests/parity.

## 2. What V2 did (reference, not copy)

V2 is more schema/data-driven than v2.5 current slice:
- `archived/compiler-v2/wire/codec.go` — generic protobuf TLV encode/decode by schema/field spec.
- `archived/compiler-v2/dialect/*` — descriptor-driven schema/opcode/carrier/ABI pins (`profiles.json`, `opcodes.go`, lookup).
- `archived/compiler-v2/emit/*` — typed emitter using `schemaID/no/opcode` lookups; separates graph/control/values/operators/callers.
- `archived/compiler-v2/assembly/*` — typed assembly packing via schema/field lookup.
- `archived/compiler-v2/validate/*` — schema-aware field validation.

Lesson to take: **data-driven schema/opcode/field addressing + typed lowering functions**.  
Lesson to avoid: do not make semantics stringly/opaque; do not hide missing ID/role resolution behind permissive encoding.

## 3. P7 target architecture for v2.5 (generic, extendable)

### Core principle
One typed lowering path: `IR + sema facts + toolchain/gen/mirror IDs -> wire messages`. No per-project switches, no string-name semantics for core resolution.

### Proposed package responsibilities
- `internal/emit`: only IR->wire message lowering (graph/rule/func/stmt/expr/value/call). No file IO.
- `internal/assembly`: blob naming/wrapping, graph blob layout, assembly/manifest outputs (as needed by stock parity).
- `internal/validate`: structural + semantic-wire invariants (schema/required fields/ID roles/link consistency).
- `internal/oracle`: stock-vs-v2.5 compile/parity harness (fixture + corpus).
- `internal/wire`: codec/constants/helpers only (already present).

### Generic mechanism (do this, not fake names)
1. **Opcode/shape tables (typed constants)**  
   Central map for statement/call/operator/control opcodes and caller names where stock requires them.
2. **Typed lowerers by category**  
   `lowerGraph`, `lowerFuncDef`, `lowerRule`, `lowerVarDef/Local`, `lowerStmt`, `lowerExprValue`, `lowerCall`, `lowerLValue/Store`.
3. **ID/role resolvers (typed inputs)**  
   - type IDs / storage IDs / return type IDs / defparam type+outtype
   - graph registration ID / display path / pos strings
   - event IDs, property IDs, component IDs, script IDs, graph func IDs/positions
   - resource/enum carriers/boxed-int64 rules
   Source: pinned mirror/builtin/editor/project symbol tables (already loaded in toolchain/generation) + V1 evidence.
4. **Operand role model**  
   Reuse/port V1 role concept (value/type/property/event/script/resource/graph-id etc.) so FuncCaller params are encoded by role, not ad hoc.
5. **Explicit unsupported diagnostics**  
   Unknown/unresolved category => `emit.unsupported.<category>` with span+detail; never silent wrong wire.

## 4. Full P7 inventory (must cover before claiming P7 done)

### 4.1 Graph / function / rule shape
- [ ] Graph message fields: `f1` registration ID, `f4` functions, `f5` name, `f6` declare; rules/variables as required.
- [ ] Graph ID format parity (`stock base64("./Assets/...fcg")` / editor blob ID rules as applicable).
- [ ] Func def caller: `f1 pos`, `f2 name`, `f3=1011`, `f4 params list (position strings)`, `f5 body`, `f8 DefParamInfos`, `f9 return type`, `UseUpvalue` when out params.
- [ ] Param defs: type/outtype/upvalue flags, local slot positions.
- [ ] Event rule wrapper: `Rule{f1 eventTypeID, f2 FuncCaller}`.

### 4.2 Statements / control
- [ ] `DefLocalVar` (2004) param layout: decl pos, init/value, type info (boxed int64/storage id rules).
- [ ] Return (1006) value/no-value.
- [ ] SetLocalVarByIndex (94) / GetLocalVarByIndex (95).
- [ ] Set/GetSelfGraphProperty (2013/2014) and graph field access.
- [ ] If/else/elseif (1001) with CodeBlock subcallers and stock param shape.
- [ ] While (1007), for-index (1002), for-range (1020), break (1004), continue (1005).
- [ ] Expr stmt / call stmt / block stmt / funcpoint assign.

### 4.3 Calls / expressions / lvalues
- [ ] Builtin API call (Type = API ID / role-specific).
- [ ] Local function call (1014) / local async start (1015).
- [ ] Graph function invoke/start (1012/1013) with receiver/graph id/pos/args layout.
- [ ] Indirect func value invoke/start (55/56).
- [ ] Unary/binary/compare/arithmetic/bitwise/not opcodes and operand encoding.
- [ ] Member/property access, index read/write, vector get/set/ctor, collection read/write/indexed update.
- [ ] Cast/typeof/tuple/list/map/entity refs/locstring/funcpoint values.
- [ ] Out params / upvalue behavior.

### 4.4 Types / values / IDs
- [ ] Storage type IDs vs semantic type IDs (V1 `storageTypeIDFor` / carriers / boxed int64 rules).
- [ ] Scalar defaults/carriers (int/float/bool/string/object/int64/color/vector/etc.).
- [ ] Enum/resource/property/event/script type IDs and operand encoding roles.
- [ ] Nil/default/entity/globalEntity/thisEntity.

### 4.5 Assembly / manifest / validate / parity
- [ ] Assembly `.fccb` messages for enums/components/aliases/funcpoint/tuple/event/custom types as required.
- [ ] Graph blob wrapping/envelope + manifest rows/ScriptDepend/GraphID2Path parity as required by stock.
- [ ] Validate required fields/roles/links (not just "has name").
- [ ] Oracle parity: fixture field-level diff + corpus/project parity evidence (PVZFCC/fish-it), not only "blob count/0 diag".

## 5. How to execute P7 "all at once" safely (recommended)

1. **Freeze inventory matrix** (this doc + V1 symbol list) before coding more emit cases.
2. **Refactor emit skeleton** into typed category dispatch:
   - keep `wire` codec as-is;
   - replace fake stmt/expr names with either real lowering or explicit unsupported-by-category.
3. **Implement by dependency order with gates**:
   - IDs/type resolver + graph/func/rule/param/defparam/return/localdecl
   - value/literal carriers + local/field load-store + return
   - calls/operators/control
   - collections/property/resource/event/tuple/vector/funcpoint
   - assembly/manifest/validate
4. **Evidence gates per step**:
   - unit fixtures (small .fcg) + field-level stock diff.
   - `go test ./compiler-v2.5/... -count=1`
   - `go vet ./compiler-v2.5/...`
   - stock-vs-v2.5 harness on PVZFCC/fish-it (Assets + editorGen).
5. **Only claim done when** parity evidence exists (artifact/wire equivalence criteria defined) or remaining diffs are explicitly classified with evidence.

## 6. Things to simplify/revert in current v2.5 P7 slice

- Replace fake FuncCaller names (`var/assign/if/...`, `binary/member/index/call` placeholders) with real mappings or explicit unsupported categories. Fake names are dangerous because they look "implemented".
- Keep `Emit(prog, gen)` (gen needed for IDs/mirror) but thread only typed data needed; do not pass mutable/global state.
- Centralize opcode constants + field builders (avoid scattering magic numbers).
- Make oracle harness print top diag categories and first mismatched field paths for fixtures (for systematic parity).
- Do not add project-specific switches; do not parse strings to recover semantics.

## 7. Immediate next coding step (after audit)

Build a **P7 mapping matrix** in code-adjacent form (tests/fixtures list) starting from V1 `opcodes.go` + `graphfile.go` + `emit_lower.go` + `control.go`:
- implement graph ID/pos format + func return type/param defs/local decl/return fully for fixture parity,
- then call/assign/if/for,
then rerun fixture diff + PVZFCC/fish-it harness.

(End of audit)
