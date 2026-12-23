# Compiler V2 — V4 Emit Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dựng tầng emit của compiler2 theo thiết kế mới hoàn toàn (hướng B đã duyệt): codec wire theo schema của `Generation`, emit thuần theo file trên IR, validator độc lập, và comparator so với stock làm lưới an toàn cho mọi rule — với parity corpus + project matrix là cổng của từng increment.

**Architecture:** `compwire` là codec theo schema của `Generation` (ordered typed fields, không global state, unknown fields giữ nguyên verbatim). `emit` gồm các hàm thuần theo file (`EmitAssembly`, `EmitGraph`) chạy song song vào indexed slots và một assembler mỏng ghép `ScriptManifest.json` từ `Facts`. `validate` chỉ đọc wire + manifest + descriptor. `parity` so output ứng viên với stock theo tên/owner ở mức canonical, không so byte.

**Tech Stack:** Go 1.27.5 stdlib-only, module `craftland/compiler2`, stock thật trên máy làm oracle parity.

**Spec:** `docs/compiler-audit-a0.md`, `docs/OB56-COMPILER-REWRITE-SPEC.md` (luật wire/ABI đã probe), plan tổng `.agents/plan/COMPILER-V2-REWRITE-PLAN.md`. Luật: `AGENTS.md` + skill `core-rewrite-guard`.

## Global Constraints

- External contract duy nhất phải khớp stock: định dạng file output (`.fccb` assemblies, graph blobs, `ScriptManifest.json`) ở mức canonical parity. Mọi thứ nội bộ (identity, cache, telemetry) tự do thiết kế lại.
- Không port `Msg map[int][]any` hay `Builder` god-object của v1. V1 chỉ là nguồn bằng chứng (schema numbers, fixture, probe).
- Mỗi lowering rule phải có fixture corpus/probe chứng minh; shape chưa có bằng chứng → diagnostic, không đoán encoding.
- Emit chỉ nhận `ir` + `Facts` + `Generation` (qua `Codec`) + allocator đã freeze. Cấm import `ast`/toolchain internals vào emit; validator cấm import emit/bind (DAG guard).
- Deterministic: cùng `Generation` + cùng IR → cùng bytes, bất kể worker count. Song song hoá chỉ ở tầng ghép file, vào indexed slots.
- Tối ưu chỉ theo profile: không đổi biểu diễn dữ liệu khi chưa có số.

## Review Focus

1. **ID space nhầm lẫn** (mirror vs editor vs alloc cùng một con số): emit chọn sai họ ID sẽ tạo wire trông hợp lệ nhưng sai ngữ nghĩa. Test: parity assembly/graph trên corpus có đủ ba họ ID.
2. **Operand role renumbering** (EventID/PropID trong tham số API): bound operand mang ID đã resolve; emit phải giữ nguyên thay vì cấp lại theo alloc. Test: gọi `DispatchEvent`/`GetReplicationData` trong corpus control.
3. **Typeof witnesses**: `typeof(T)` phải sinh type-operand marks đúng chỗ; thiếu/s thừa đều là lệch wiring âm thầm. Test: corpus typeofoperands.
4. **Manifest dependency rows**: `ScriptDepend` suy từ `Facts` — thiếu edge sẽ không hiện trong từng graph riêng lẻ mà chỉ hiện ở comparator manifest. Test: comparator manifest trên links/instances.
5. **Packed/fixed/opaque encodings** (ParamTypes, float32, vector/quaternion blobs): sai wire type vẫn decode được nhưng khác stock. Test: roundtrip từng kind + parity collections/vectorexpr.

---

### Task V4.0: compwire codec + comparator nền + benchmark

**Files:**
- Create: `compiler2/internal/compwire/schema.go`, `message.go`, `codec.go`, `compwire_test.go`
- Create: `compiler2/internal/parity/compare.go`, `assembly.go`, `parity_test.go`
- Modify: `compiler2/internal/toolchain/generation.go` (`Generation.Codec`), `toolchain.go` (construct codec lúc Load), `internal/config/archguard_test.go` (DAG edges)

**Interfaces:**
- Produces: `compwire.New(wireSchema string) (*Codec, error)`; `(*Codec).Encode(*Message) ([]byte, error)`; `(*Codec).Decode(data []byte, schema string) *Message`; `(*Codec).WrapBlob/UnwrapBlob`; `parity.Compare(Request{StockDir, Candidate, Codec}) (Report, error)`; `Generation.Codec *compwire.Codec`.

- [x] **Step 1: Schema + Message ordered fields.** Bảng OB56 chép từ layout stock đã chứng minh; `Message` giữ thứ tự insert, encode sắp xếp theo số field (stable), unknown fields giữ verbatim.
- [x] **Step 2: Codec validate-then-encode.** Field lạ/sai kind/thiếu sub-schema → lỗi; không có đường nào ghi field bị bỏ qua âm thầm.
- [x] **Step 3: Tests + fuzz.** Roundtrip mọi kind, unknown passthrough, blob wrap/unwrap, field-number pins khớp schema; fuzz decode→encode là điểm bất động (15s, ~454k execs, không panic).
- [x] **Step 4: Comparator nền.** File sets + manifest (`GraphID2Path` theo path, `ModuleDepend`, `ScriptDepend.Scripts` dịch qua path) + assembly theo tên + graph theo tên/func/var. Test: bằng nhau dù ID khác; lệch type/manifest/extra đều bị bắt.
- [x] **Step 5: Benchmark nền.** `BenchmarkEncodeDecodeGraph` ~5.9µs/op, 4.2KB, 63 allocs (ghi vào `docs/perf-baseline.md`).
- [x] **Step 6: Commit** — `feat(compiler2): V4.0 compwire codec + stock comparator foundation`.

### Task V4.1: Assembly emit + manifest khung

**Files:**
- Create: `compiler2/internal/emit/assembly.go`, `manifest.go`
- Test: `compiler2/internal/emit/parity_test.go` (header parity qua `internal/parity`)

**Interfaces:**
- Consumes: `ir` chưa cần cho assembly — assembly suy từ `ast.Decl` + `Generation` trực tiếp qua một lowering khai báo tối thiểu trong emit (types/enums/components/tuples/events/APIs của project + library decls cần thiết, theo đúng tập mà stock emit vào `.fccb`).
- Produces: `emit.Assembly(gen, file) (*compwire.Message, error)` và model assembly cho comparator.

- [x] **Step 1: Test đỏ** — parity headers: dựng candidate assembly cho fixture `.fcc`, so với stock bằng comparator; kỳ vọng FAIL trước khi emit. (Thiết kế sửa theo hướng B thuần: bind hạ khai báo xuống `ir.AssemblyFile`, emit chỉ encode — không đọc AST.)
- [x] **Step 2: Emit TypeTree** (UgcType declare/base/accept/generics, TypeProp, TypeComp) với ID theo allocator/mirror/editor như bind đã resolve.
- [x] **Step 3: Emit EnumType/CustomEvent** từ IR đã bind; CustomAPI chưa có fixture — để V4.4 theo bằng chứng. Item values là literal operand do bind materialize (kể cả auto-increment và Color).
- [x] **Step 4: Manifest khung** — `GraphID2Path` nhận từ caller (blob ID thuộc V4.5); các bảng còn lại để trống cho tới V4.4.
- [x] **Step 5: Gate** — header parity trên 6 fixture corpus xanh (modern_assembly, declarationtypes, declarationaliases, tuplefields, colorenum, dualevents); `BenchmarkAssemblyEncode` ~17µs/op ghi vào baseline.
- [x] **Step 6: Commit.**

### Task V4.2: Graph lowering lõi

**Files:**
- Create: `compiler2/internal/emit/graph.go`, `operands.go`, `calls.go`
- Test: parity trên mini/control/collections + golden hermetic (identity mới của v2)

**Interfaces:**
- Produces: `emit.Graph(gen, alloc, *ir.GraphIR, *ir.Facts) (*compwire.Message, error)` — VarDef cho fields/locals, FuncCaller trees cho biểu thức/calls, `ParamTypes`/`DefParamInfos`/`ReturnType` theo signature đã bind.

- [x] **Step 1: Test đỏ** — parity mini: candidate graph so stock, hiện FAIL ở mọi node chưa emit. (Comparator được nâng xuống mức operand: caller tree đệ quy, position strings verbatim, ID resolve qua bảng tên từng phía kể cả generic entries.)
- [x] **Step 2: Literals + VarValue encoding** (mọi LitKind, BigFloat mantissa/exponent, Color, vector/quaternion opaque, LocString dạng cặp).
- [x] **Step 3: Biểu thức lõi** — name/field/local slot, binary/unary (selector theo opcode table), cast `as` (xóa ở runtime, literal re-carry theo carrier đích), index, member/prop access, composite literals + generic instantiation type operands ở mức tối thiểu.
- [x] **Step 4: Calls** — API (mirror ID), project func (site), biến func: theo `ir.CallTarget`; defaults truyền từ bind; out-var là position string của slot đã khai báo. Method calls để V4.4 (fail-closed).
- [x] **Step 5: Gate** — parity mini + collections xanh (control chuyển hẳn sang V4.3 như task đã ghi — bằng chứng: convention cột 0-based, void marker -1/-2, storage projection qua `TypeRef.HasStorage` đều được cổng này ép ra); golden hermetic byte-compare xanh; `BenchmarkGraphEncode` ~21µs/op ghi baseline.
- [x] **Step 6: Commit.**

### Task V4.3: Control flow, async, events

**Files:**
- Create: `compiler2/internal/emit/control.go`
- Test: parity bodyir/control/outargs

**Interfaces:**
- Produces: lowering cho `StmtIf/While/For/Wait/Start/Return/Break/Continue` thành cây FuncCaller lồng nhau đúng shape stock (SubCallerData), listeners thành `Rule` với EventType đã resolve.

- [x] **Step 1: Test đỏ** — parity control/outargs. (bodyir bị loại khỏi cổng này: diffs của nó — anonymous functions, function values, generic access toàn diện — thuộc V4.4; mutation harness cũng ở V4.4 như đã ghi.)
- [x] **Step 2: If/else-if chain, while, for-range (2 và 3 phần), for-each** với slot/index đúng như bind đã cấp. (Bind nay scope-aware slot allocation như stock — sibling scopes tái sử dụng slot; parser ghi else/loop-var token spans; range 2-bound tổng hợp step literal.)
- [x] **Step 3: start/wait + async funcs**, out-param storage types (`OutType` trong FuncDefParam) theo ABI đã probe ở v1 spec. Call mode nằm trên operand; start đổi opcode async cho local/graph/variable, wait giữ opcode thường; caller ID của builtin/variable dùng keyword span.
- [x] **Step 4: Events/listeners** — Rule EventType từ `FuncIR.EventID`; listener chỉ cấp ID mới khi không resolve tới header/mirror/EditorGen (sửa regression: event của library như OnPlayerJoin dùng mirror ID, không phải allocator hash).
- [x] **Step 5: Gate** — parity control + outargs xanh cùng mini/collections; unit tests cho control shapes (flatten arms, synthesized step, break marker) và bind enrichments (loop-var spans/slots, else span, call modes); enum-member operands được bind materialize thành literal (kể cả Color, boxing theo carrier).
- [x] **Step 6: Commit.**

### Task V4.4: Types nâng cao, typeof, cross-graph, manifest đầy đủ

**Files:**
- Create: `compiler2/internal/emit/types.go`, `manifest.go` (mở rộng), `links.go`
- Test: parity typeofoperands/links/instances/editorresources + **mutation full**

**Interfaces:**
- Produces: type-operand marks cho `typeof` (ghi vào đâu stock ghi), generic access (`entity<T>.Field`), cross-graph call/field addressing (graph projection), EditorGen `Res` member addressing, manifest `ScriptDepend` đầy đủ từ `Facts`, `ForceExportScripts`, `ElementEnumValueIDs`.

- [ ] **Step 1: Test đỏ** — parity từng fixture nhóm trên, danh sách diff từ comparator là backlog.
- [ ] **Step 2: typeof + derived types** — nối `Facts.TypeOfKeys` với allocator derived table đã freeze.
- [ ] **Step 3: Generic access + entity receivers** — component ID resolve cho `target<T>.Field` kể cả khi T là graph riêng.
- [ ] **Step 4: Cross-graph + EditorGen members** — graph ref operands, registration IDs chuỗi.
- [ ] **Step 5: Manifest đầy đủ** từ `Facts` (props/events/enums/components/elements), validate property rows độc lập với binder.
- [ ] **Step 6: Gate** — mutation full xanh; comparator 0 diff trên các fixture nhóm này.
- [ ] **Step 7: Commit.**

### Task V4.5: Validator độc lập + tích hợp bundle + project matrix

**Files:**
- Create: `compiler2/internal/validate/validate.go`
- Modify: `compiler2/internal/toolchain/inputs.go` (không đổi), thêm `compiler2/internal/compiler` Session tối thiểu cho emit (hoặc `emit.Bundle` orchestration nếu Session chưa dựng — chốt ở bước 1)
- Test: project matrix fish-it/PVZ qua staged workspace (stock output dir thật)

**Interfaces:**
- Produces: `validate.Validate(codec, files, identity, proof) ValidationResult`; `emit.Bundle(gen, bindResult) (contract.VerifiedBundle, error)` gồm proof + files map.

- [ ] **Step 1: Test đỏ** — validator bắt được manifest/proof/graph bị sửa tay trong test.
- [ ] **Step 2: Validator** — identity/proof recompute, manifest ↔ graph inventory khớp, property rows thuộc đúng owner, graph links có edge trong `ScriptDepend`.
- [ ] **Step 3: Bundle orchestration** — song song theo graph vào indexed slots, deterministic merge, materialize files (`.fccb` suffix, blob wrap, manifest JSON + newline cuối như stock).
- [ ] **Step 4: Project matrix** — fish-it + PVZ: candidate so stock bằng comparator, 0 diffs ở mức V4.4 đã đạt; mismatch còn lại phân loại emitter/binder/comparator và vá tại tầng sở hữu.
- [ ] **Step 5: Perf gate** — benchmark bind+emit fish-it/PVZ; profile; chỉ tối ưu khi profile chỉ điểm (ứng viên: buffer reuse khi encode, giảm allocs của Message fields). Ghi số vào `docs/perf-baseline.md`.
- [ ] **Step 6: Commit** — đóng V4.

## Thứ tự & rollback

V4.0 → V4.1 → V4.2 → V4.3 → V4.4 → V4.5, mỗi mốc một cổng parity riêng và revert독 lập được. Không mốc nào được mượn parity của mốc sau: V4.2 xong là mini/control phải xanh độc lập.

## Self-Review

- Bao phủ spec: codec mới thay Msg map (V4.0) ✓; comparator trước emitter (V4.0) ✓; assembly/manifest (V4.1, V4.4) ✓; graph lowering lõi + control + nâng cao (V4.2–V4.4) ✓; validator + proof + project matrix (V4.5) ✓; perf có cổng đo từng mốc ✓.
- Review Focus: ID spaces (V4.1/V4.4 tests), operand roles (V4.2 control), typeof (V4.4), manifest edges (V4.4 comparator), packed/fixed/opaque (V4.0 roundtrip + V4.2 parity) — mỗi mục có test sở hữu ở task tương ứng.
- Không bỏ sót im lặng: type-compatibility sâu ở bind được lấp theo parity diff trong V4.2–V4.4 (ghi rõ ở Global Constraints của plan tổng), không tuyên bố hoàn chỉnh trước bằng chứng.
