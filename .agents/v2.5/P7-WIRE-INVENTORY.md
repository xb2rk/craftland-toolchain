# P7 Wire/Emit/Assembly Inventory (v2.5)

Mục tiêu: làm P7 “một thể” theo inventory có evidence, không vá diff-check mò.

> **2026-12-28:** Audit V1-first chi tiết (mọi shape có `file:line`) nằm ở
> [`P7-AUDIT.md`](P7-AUDIT.md) và **thắng** file này khi mâu thuẫn — đặc biệt:
> Return luôn có đúng 1 param (void = empty VarValue, không f9); If params =
> cond của từng arm (else = literal `true`); operators f9 theo kiểu kết quả;
> storage-ID là decision list 9 bước. Các khẳng định cũ ở §§5–8 dưới đây chỉ
> còn giá trị lịch sử.
Nguồn authority/evidence:
- V1 behavior/reference: `archived/compiler-v1/internal/bind/*`, `archived/compiler-v1/internal/emit/*`, `archived/compiler-v1/internal/compwire/*`, `archived/compiler-v1/internal/compiler/*`
- V2 kiến trúc tham khảo: `archived/compiler-v2/wire/*`, `archived/compiler-v2/dialect/*`, `archived/compiler-v2/emit/*`, `archived/compiler-v2/assembly/*`, `archived/compiler-v2/validate/*`
- v2.5 hiện tại: `compiler-v2.5/internal/{wire,emit,assembly,validate,session,oracle,ir,lower,sema,toolchain}`
- Grammar authority: `docs/REFERENCE-INDEX.json` -> `project.fc-format/docs/GRAMMAR.md` (ngữ nghĩa ngôn ngữ), OB56 wire shape lấy từ V1/stock evidence.

## 1. Trạng thái hiện tại (đã có)

- Pipeline đã nối: `source -> sema -> lower -> emit -> validate -> assembly` (`compiler-v2.5/internal/session/session.go`).
- `wire` có schema-driven codec + field constants (`compiler-v2.5/internal/wire/*`).
- `emit` đã có nền thật (một phần): graph `f1/f5/f6`, func def `f2/f3/f4/f5/f8/f9` (scaffold), return/deflocal/get-set local/get-set self graph/control flow cơ bản, unary/binary compare+arithmetic+bitwise+not, literal scalar.
- Chưa parity: graph BlobID editor thật, param/var spans thật, local slot/param layout đầy đủ, call/expr/lvalue/type/resource/event/property/tuple/vector/collection/funcpoint đầy đủ, assembly/manifest/validate parity, stock parity corpus.

## 2. Nguyên tắc P7 (bắt buộc)

- Generic bằng **typed mapping tables + typed resolvers**; không stringly semantic resolution.
- Không hardcode project/graph/enum/ID cụ thể để vá output.
- Không fake wire name cho “có vẻ chạy” (`var/if/assign` placeholder là sai hướng). Case chưa map => `emit.unsupported.<category>` có span.
- Dùng stock/V1 evidence cho opcode/field/role/ID semantics; không đoán.
- Single-read snapshot/generation boundary giữ nguyên (emit không đọc file).

## 3. V1 Opcode Inventory (source: `archived/compiler-v1/internal/bind/opcodes.go`)

| Const | Value | Ý nghĩa |
|---|---:|---|
| `OpSetLocalVarByIndex` | 94 | Gán local theo slot index |
| `OpGetLocalVarByIndex` | 95 | Đọc local theo slot index |
| `OpBitwiseCommon` | 117 | Bitwise op chung (selector param) |
| `OpProcessCtlIf` | 1001 | If/branch control |
| `OpProcessCtlForIndex` | 1002 | Numeric for/index loop |
| `OpProcessCtlBreak` | 1004 | Break |
| `OpProcessCtlContinue` | 1005 | Continue |
| `OpProcessCtlReturn` | 1006 | Return |
| `OpProcessCtlWhile` | 1007 | While |
| `OpCodeBlock` | 1011 | Code block / func-def caller type |
| `OpInvokeLocalFunc` | 1014 | Gọi local func |
| `OpInvokeLocalFuncAsync` | 1015 | Start local func async |
| `OpProcessCtlForRange` | 1020 | For-range loop |
| `OpCompare` | 1060 | Compare/logical compare selector |
| `OpArithmetic` | 1061 | Arithmetic selector |
| `OpNot` | 1065 | Not |
| `OpDefLocalVar` | 2004 | Khai báo local var |
| `OpSetSelfGraphProperty` | 2013 | Gán graph field của self graph |
| `OpGetSelfGraphProperty` | 2014 | Đọc graph field của self graph |
| `OpSetGraphField` | 2002 | Set graph property (graph target) |
| `OpGetGraphField` | 2003 | Get graph property (graph target) |
| `OpInvokeFunctionValue` | 55 | Invoke func value |
| `OpStartFunctionValue` | 56 | Start func value |
| `OpInvokeGraphFunc` | 1012 | Invoke graph func |
| `OpStartGraphFunc` | 1013 | Start graph func |
| `OpThisEntity` | 10000 | thisEntity runtime |
| `OpGlobalEntity` | 10002 | globalEntity runtime |

Sentinels:
- `RetVoid = uint64(-1)` (18446744073709551615)
- `RetSub  = uint64(-2)` (18446744073709551614) (marker return type cho statement caller)

## 4. Graph Wire Shape (V1 evidence: `bind/graphfile.go`)

### Graph (`Graph`)
- `f1` (`GraphFieldID`): graph registration/blob ID
  - V1: editor blob ID khi có editor snapshot (`loader.EditorSnapshot.BlobID`), fallback `own://` + displayPath.
  - Stock output filename/blob ID là base64(prefix + displayPath) (editor mode).
- `f2` (`GraphFieldRules`): list `Rule` event listeners.
- `f3` (`GraphFieldVariables`): list `VarDef`.
- `f4` (`GraphFieldFunctions`): list `FuncCaller` (func def).
- `f5` (`GraphFieldName`): graph name.
- `f6`: declare value (`graphDeclareValue`).
  - V1: base `12`; +1 nếu static; +8 nếu platform != client.

### VarDef (graph field)
- `f1` (`VarDefFieldID`): `"<displayPath>:<line>:<col>"` của field name token.
- `f2` (`VarDefFieldName`): tên field.
- `f3` (`VarDefFieldTypeID`): storage type ID.
- `f4` (`VarDefFieldValue`): default `VarValue` (submessage).

### FuncDef caller (`FuncCaller`, type=1011)
- `f1` (`FuncCallerFieldID`): pos string của func name token.
- `f2` (`FuncCallerFieldName`): func name.
- `f3` (`FuncCallerFieldType`): `1011`.
- `f4` (`FuncCallerFieldParams`): `VarValue` ListVal chứa các param position strings.
- `f5` (`FuncCallerFieldSubCallerData`): statements body.
- `f8` (`FuncCallerFieldDefParamInfos`): list `FuncDefParam`.
- `f9` (`FuncCallerFieldReturnType`): return type ID (hoặc `RetVoid`).
- `f10` (`FuncCallerFieldUseUpvalue`): có khi có out param.

### FuncDefParam
- `f1` (`FuncDefParamFieldIsUpvalue`): out param = 1.
- `f2` (`FuncDefParamFieldType`): type ID (out param dùng PinString).
- `f3` (`FuncDefParamFieldOutType`): type ID thật.
- (Corrected 2026-12-28: schema/V1 `compwire` agree on 1/2/3 above; the
  previous f1/f2 order in this doc was swapped.)

### Rule (event listener)
- `f1`: event type ID.
- `f2`: FuncCaller def (name/pos/type=1011/body/params/defparams...). Event rule không set return type f9 như function thường (V1 trả wrapper trước).

## 5. Statement/Value Lowering Shape (V1 evidence)

### Return
- Caller: name `Invoke ProcessCtlReturn`, type `1006`.
- Params: `[value]` hoặc none.
- Có `f1` pos.

### Local decl
- Caller: `Invoke DefLocalVar`, type `2004`.
- Params: `[VarValueString(declPos), initValue, typeOperand]`.
- `typeOperand` là boxed int64/storage type (`wire.BoxedInt64Value` / `VarValueInt64` shape theo V1 helper).
- Statement caller return type = `RetSub`.

### Local read
- Caller: `Invoke GetLocalVarByIndex`, type `95`.
- Params: `[VarValueInt(slotIndex), VarValueString(param/localPos)]`.

### Local write
- Caller: `Invoke SetLocalVarByIndex`, type `94`.
- Params: `[VarValueInt(slotIndex), rhsValue, VarValueInt(mode), VarValueString(localPos)]`.
- Statement caller return type = `RetSub`.

### Graph field read (self)
- Caller: `Invoke GetSelfGraphProperty`, type `2014`.
- Params: `[VarValueString(fieldPos)]`.

### Graph field write (self/local graph field by symbol)
- Caller: `Invoke SetSelfGraphProperty`, type `2013`.
- Params: `[VarValueString(fieldPos), rhsValue, VarValueInt(mode)]`.
- `mode=0` cho `=`, selector cho compound theo type/operator (V1 `propertyAssignmentMode`).

### Graph property read/write (target graph / external graph field)
- Read: `Invoke GetGraphProperty`, type `2003`, params `[receiver, graphID, fieldPos]`.
- Write: `Invoke SetGraphProperty`, type `2002`, params `[receiver, graphID, fieldPos, rhs, mode]`.

### Control flow
- If: `Invoke ProcessCtlIf` (1001), params `[cond]` (+ extra bool true khi có else theo V2/V1 shape), subcallers = code blocks/branches.
- While: `Invoke ProcessCtlWhile` (1007), params `[cond]`, subcallers body.
- For index: `Invoke ProcessCtlForIndex` (1002), params vars+bounds.
- For range: `Invoke ProcessCtlForLoopRange` (1020), params key/value spans + iter.
- Break: 1004. Continue: 1005.
- CodeBlock caller: type 1011, name `CodeBlock`, params empty ListVal marker, subcallers body.

### Calls
- Local func: `Invoke <name>` type `1014` (async start `1015`), operands `[posString, ListVal(args)]`.
- Graph func: `1012` / start `1013`, operands `[receiver, graphID, funcPos, ListVal(args)]`.
- Function value indirect: `55` / start `56`, operands `[receiverFuncValue, ListVal(args)]`.
- Builtin/project API: caller type = API ID; name `Invoke <name>`; params=args (or role-mapped).
- Return type field (`f9`) set khi call có result type.

### Operators
- Compare (`1060`): params `[left, Int(selector), right]`, ret bool.
- Arithmetic (`1061`): params `[left, Int(selector), right]`, ret numeric.
- BitwiseCommon (`117`): params `[left, right, Int(selector)]`, ret int.
- Not (`1065`): params `[operand]`, ret bool.
- String concat: builtin `Connect` (UniqueAPI), ret string.

Selector (V1):
- Compare: `<1 <=2 >=3 >4 ==5 !=6 &&7 ||8`
- Arithmetic: `+1 -2 *3 /4 %5`
- Bitwise: `&6 |7 ^8 <<9 >>10`

## 6. Type/Value/ID Rules (phải map đúng)

### Storage type ID (V1 `storageTypeIDFor` / carriers)
- `nil` inferred local storage type = `RetSub` (-2) (E-021).
- alias -> `object` carrier.
- function signature -> `FuncPoint` type.
- Property storage carrier là int64 (mirror-derived).
- builtin/project enum storage theo mirror/decl rules.
- collection family erased theo collection ABI (`List/Map/Dict` etc), tuple có rule riêng.
- fallback named type ID.

### Value encoding
- Scalars qua carrier (`carrier.Table.EncodeLiteral` / wire helpers): int/int64/float/bool/string/color/vector/quaternion.
- Bool VarValue: `f2=2, f3=1, f4=bool`.
- List literal: `ListVal`.
- Map literal: `IsMap + MapValue{Keys,Values}`.
- Nil: empty VarValue (hoặc typed nil cast theo context).
- Entity refs: runtime ThisEntity/GlobalEntity callers or entity ref value theo operand context.
- FuncPoint value: ListValue `[receiver, graph, slot]`, IsFuncPoint=1.

### IDs cần resolver
- Graph ID/BlobID + display path.
- Type IDs / storage type IDs / return type IDs.
- FuncDefParam Type/OutType.
- Event type IDs.
- Property IDs / component IDs.
- Graph function IDs/positions (local graph call).
- Builtin API IDs.
- Resource/enum values/carriers.

## 7. Assembly / Manifest / Validate (P7 đầy đủ)

### Assembly (`.fccb`)
V1 `emit/assembly.go` tạo `Assembly` message cho header `.fcc` (và tuple-only case theo rule):
- `TypeTree{TypeMap,CmpProps,Components,...}`
- `CustomEnumData`, `CustomEventData`
- UgcType/EnumType/TypeProp/TypeComp/CustomEvent message shapes theo compwire schema.
- Graph `.fcg` không emit assembly trừ case đặc biệt (hiện rule header-only).

### Manifest / files
V1 `emit/files.go` + `bundle.go`:
- Output graph blob + `.fccb` + `ScriptManifest.json`.
- Blob ID lấy từ editor snapshot (`BlobID(file)`), wrapped bytes.
- Manifest có `GraphID2Path`, `ScriptDepend`, module/element/resource/property dependencies (đủ theo stock parity target).
- Reject khi diagnostics unresolved / empty graph inventory / invalid links.

### Validate
- Wire schema/field/type checks (`compwire`/validate).
- Required graph/function/stmt/value invariants.
- Link/row consistency (manifest/property/dependency).

## 8. v2.5 TODO matrix (làm theo thứ tự)

### P7-A Foundation IDs/shape
- [ ] Editor BlobID/prefix cho graph `f1` (dùng editorGen symbol/meta evidence).
- [ ] Span chính xác cho func/param/field/stmt/expr (AST span -> display path).
- [ ] Param DefParamInfo đầy đủ + out/upvalue + UseUpvalue.
- [ ] Local slot order đầy đủ (params + locals + loop iterators + anonymous func slots).

### P7-B Core stmts/exprs
- [ ] DefLocalVar type operand đúng shape mọi case.
- [ ] Local/field/graphfield/property/index assignment modes.
- [ ] Compare/arithmetic return type đúng (bool/numeric/int64/float/bigfloat rules).
- [ ] If/while/for-index/for-range codeblock layout đúng stock.
- [ ] Call target resolution: local func, graph func, builtin API, indirect func value, start/wait.

### P7-C Advanced values
- [ ] List/Map/Tuple/Vector/LocString/FuncPoint/Typeof/Cast/OutVar/GenericPostfix.
- [ ] Enum/resource/property/event operands by role.
- [ ] Entity component access / replication / editor graph refs.

### P7-D Assembly/manifest/validate/parity
- [ ] Assembly messages + manifest rows.
- [ ] Validate invariants mạnh.
- [ ] Fixture field-diff harness (stock decode vs v2.5).
- [ ] PVZFCC + fish-it stock parity evidence.

## 9. Cách test/parity (khi được phép chạy)

- Unit: `go test ./compiler-v2.5/internal/emit ./compiler-v2.5/internal/assembly ./compiler-v2.5/internal/validate -count=1`
- Full: `go test ./compiler-v2.5/... -count=1` và `go vet ./compiler-v2.5/...`
- Harness: `FC_RELEASE_ROOT=... FC_PROJECT_ROOT=.../Assets FC_EDITOR_ROOT=.../Temp/UGCLanguage/editorGen go test ./compiler-v2.5/internal/oracle -run TestStockVsV25Smoke -v -count=1 -timeout 300s`
- Field diff fixture: decode stock blob vs v2.5 graph message, so sánh field-by-field theo schema.

## 10. Ghi chú hiện trạng v2.5

- Đã chuyển từ placeholder names sang một phần opcode/shape thật + unsupported diagnostics.
- Chưa claim P7 xong; mọi category chưa map phải được liệt kê rõ và có kế hoạch map theo inventory này.
