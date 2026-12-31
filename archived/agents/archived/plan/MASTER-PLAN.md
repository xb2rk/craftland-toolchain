# Craftland Toolchain — Master Plan

- **Ngày lập:** 2026-12-17
- **Trạng thái:** Accepted (R0, R1, R1.1/R1.2, R2 core hoàn thành; R2.5 performance + incremental L2: A-low + A-big-1 + A-big-2 + B1 xong, A-hit skipped, B2/B3 hoãn theo số đo; P2 parameterized CLI + cache management xong; P3 wrapper cutover code xong (mode off/shadow/serve, allowlist/rollback, canonical shadow parity) — T3 Studio là gate thủ công còn lại; P4 increment 1 xong (mutation/reject parity, duplicate-event fix, phân loại fish-it/DigAPet/Bee-Swarm); P4 increment 2 xong (generic type model/operand role/enum carrier/event witness, multi-line string; corpus 28/28, PVZ pass, fish-it 524/526 graph parity còn 2 graph lệch); tiếp theo: 2 graph fish-it còn lại, T3 Studio, P5 Track B; P6 tự sinh EditorGenLib cuối roadmap optional)
- **Phạm vi:** compiler FCG, cache/incremental, wrapper cho Craftland Studio, và cấu trúc monorepo cho các track ASAR/WASM/patchmod/devtools.
- **Quan hệ repo cũ:** `craftland-patcher` (branch `phase3/emit` @ `3ad503c`) được **đóng băng** làm oracle + tham chiếu; không phát triển tiếp ở đó.

---

## 1. Bối cảnh và lý do viết lại

Repo cũ đã gánh nhiều trách nhiệm trong một module Go: wrapper, merge-serve, stub-slicing, parallel-iso, remap ID, canonical compare, snapshot Meta v4, chạy sidecar Phase 3.10, ASAR specs/loader/JS runtime, tooling Python/Go/JS trộn lẫn. Kết quả:

- Wrapper phình to để bù cho compiler stock hộp đen: ID không tất định giữa các lần chạy, không incremental, không parallelism bên trong, không cache dùng lại an toàn.
- Khó bảo trì vì trách nhiệm compiler, cache, ASAR, WASM, patchmod nằm chung một chỗ; nửa JS nửa Go khó tách build/test/release.
- Chưa có người dùng bên ngoài nên chi phí đổi sang repo mới thấp; giữ repo cũ chỉ làm tốn năng lượng.

Quyết định: **repo mới `craftland-toolchain`, monorepo nhiều unit độc lập, clean-room rewrite compiler/cache/wrapper, giữ repo cũ làm oracle đóng băng.**

---

## 2. Mục tiêu, không mục tiêu

### 2.1 Mục tiêu

1. Compiler FCG **tất định**: cùng snapshot đầu vào → cùng output, không phụ thuộc map order hay số worker.
2. Compiler sở hữu **incremental, parallelism, caching** thay vì wrapper làm hộ:
   - L1 parse/declaration cache theo file, dữ liệu trước ID.
   - L2 bound HIR cache theo dependency closure (khi đo thấy đáng).
   - L3 exact bundle cache theo identity đầy đủ (được chứa ID/slot).
3. **Symbolic IR**: AST/HIR dùng `SymbolRef` (module + declaration + vị trí), chưa có ID số; ID chỉ sinh ở allocator.
4. **Dialect là dữ liệu**: compiler hash, grammar/schema version, builtin digest, bảng enum ngầm định, platform rules, feature flags đều nằm trong descriptor; thêm compiler/Studio version = thêm descriptor + fixture.
5. **Wrapper mỏng**: chỉ route/lock/telemetry/staging/fallback; Publish luôn stock direct cho tới khi package runtime gate xanh.
6. **Monorepo sạch**: `compiler/`, `wrapper/`, `tools/` (Go); `asar/`, `devtools/` (Node/TS); `patchmod/`, `lab/`, `release/`; boundary bằng package/artifact, không import chéo Go ↔ JS.
7. **Test thật**: T1 unit/golden/property/fuzz chạy CI; T2 differential với stock trên corpus PVZ/DigAPet/Bee-Swarm/Fish-it + mutation; T3 Studio/E2E/package runtime.
8. **Doc-first**: kế hoạch/contracts/gate viết trước khi code phase đó; mọi phát hiện mới cập nhật fixture + ADR.

### 2.2 Không mục tiêu (giai đoạn này)

- Không port 1:1 cấu trúc/nội bộ repo cũ; không tương thích Meta v4/proof v3/cache cũ vì chưa ai dùng.
- Không dùng emitter cho Publish trước khi có package runtime validation trên client thật.
- Không cache ID/PropID/slot xuyên generation khi chưa có rebind/remap đầy đủ.
- Không viết lại ASAR/loader runtime JS trong track compiler; ASAR là track riêng (Track B).
- Không thêm dependency Go ngoài stdlib nếu chưa có ADR; không thêm DB/index bên ngoài khi filesystem đủ.
- Không đưa thử nghiệm WASM vào production khi chưa có WABT/REA và ADR.
- Không giữ tương thích ngược cache/format cũ trong binary mới; rollback bằng binary cũ.

---

## 3. Cấu trúc monorepo

```text
craftland-toolchain/
├─ .agents/                     # plan/, memory/, archived/ (context bền vững)
├─ docs/                        # tài liệu kiến trúc/hợp đồng chính thức (khi ổn định)
├─ compiler/                    # Go module craftland/compiler: compiler + dialect + cache engine
│  ├─ go.mod
│  ├─ cmd/fcbackend/            # CLI/backend nếu cần chạy process riêng
│  └─ internal/
│     ├─ contract/              # PreparedInputs, BundleIdentity, VerifiedBundle, Backend
│     ├─ dialect/               # descriptor, implicit enum, platform rules, features
│     ├─ compwire/              # codec wire duy nhất
│     ├─ snapshot/              # đọc/chuẩn hóa input, hash, manifest
│     ├─ compiler/{lexer,parser,index,bind,ir,alloc,emit,bundle,validate}/
│     └─ cache/                 # coordinator, key, stage, archive, proof, prune
├─ wrapper/                     # Go: adapter mỏng thay fccompile_external.exe
│  ├─ go.mod                    # bổ sung khi bắt đầu R2 (vào go.work)
│  └─ cmd/fcwrap/
├─ tools/                       # Go module craftland/tools: bootstrap/verify/pin/release
│  ├─ go.mod
│  ├─ cmd/crafttool/
│  └─ internal/crafttool/
├─ asar/                        # Node/TS unit: specs, loader, runtime modules, trial patches
│  ├─ package.json
│  ├─ specs/
│  ├─ runtime/
│  └─ tests/
├─ patchmod/                    # unit riêng, bổ sung khi cần
├─ devtools/                    # fc-format/fclint v2, VS Code extension (Node/TS)
├─ lab/                         # oracle, differential, benchmark, thử nghiệm; không ship production
├─ release/                     # manifest pin chéo unit (hash compiler/wrapper/asar)
└─ .github/workflows/           # CI path-filter theo unit + integration
```

### 3.1 Trách nhiệm từng unit

| Unit        | Trách nhiệm                                                                                         | Không làm                                                            |
| ----------- | --------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| `compiler/` | Lexer/parser, index, binder/HIR symbolic, allocator, emit, validator độc lập, dialect, cache engine | Không biết argv Studio, không quản lý process wrapper, không chứa JS |
| `wrapper/`  | Nhận invocation Studio, lock project, route emitter/stock, staging, telemetry, exit code            | Không chứa thuật toán compiler/cache; không merge/remap legacy       |
| `tools/`    | `crafttool` bootstrap/verify/oracle/bench/pin/release; orchestrator                                 | Không chứa domain logic compiler/ASAR                                |
| `asar/`     | Specs, loader, runtime JS, validation/patch app.asar                                                | Không import Go; không sửa compiler                                  |
| `patchmod/` | Tool/mod riêng của game                                                                             | Không trộn build với ASAR/compiler                                   |
| `devtools/` | Formatter/lint/extension                                                                            | Không thành dependency runtime của compiler                          |
| `lab/`      | Oracle, mutation, benchmark, REA scripts, thử nghiệm                                                | Không được ship production hoặc bị production import                 |
| `release/`  | Manifest pin hash/version giữa các unit                                                             | Không chứa binary; không sửa tay                                     |

### 3.2 Quy tắc boundary

- `compiler` chỉ phụ thuộc stdlib + package nội bộ của nó. `contract`/`dialect`/`compwire` là leaf, không import ngược lên `compiler` hoặc `cache`.
- `wrapper` chỉ dùng `compiler/contract` + API backend/cache; không đọc thẳng file wire/assembly hoặc tự tính canonical.
- `tools` gọi unit bằng subprocess (`go test`, `node --test`...), không import `compiler` để tránh coupling build/verify.
- `asar`/`devtools` (Node) và Go unit chỉ giao tiếp qua artifact JSON/CLI, không import chéo ngôn ngữ.
- Mỗi unit có version riêng; `release/manifest.json` (sinh bởi `crafttool`) pin bộ version tương thích.
- CI dùng path filter: sửa `asar/` không chạy test compiler trừ khi đổi contract/release manifest; root integration luôn chạy khi merge.

---

## 4. Kiến trúc compiler

### 4.1 Pipeline

```text
PreparedInputs (immutable snapshot)
  → Lexer/Parser (song song theo file, merge theo thứ tự chuẩn)
  → DeclarationIndex (sort hoàn toàn, không map order)
  → Binder/Resolver → Typed HIR dùng SymbolRef (chưa có ID số)
  → Allocator (hàm thuần, thứ tự toàn cục cố định) → IDMap + SlotPlan
  → Emitter → wire/assembly/graph + manifest
  → Validator độc lập (không dùng lại code emitter)
  → VerifiedBundle (outputs + manifest + binding/proof + diagnostics)
```

### 4.2 Nguyên tắc dữ liệu

- **Trước allocator:** mọi tham chiếu là `SymbolRef` (module, declaration, vị trí, import path), không có TypeID/PropID/EventID/GraphID/slot.
- **Sau allocator:** `IDMap`/`SlotPlan` thuộc đúng generation hiện tại; luôn đi cùng manifest + binding evidence.
- **Không cache ID/slot xuyên generation** trừ khi exact bundle cache keyed bởi `BundleIdentity` đầy đủ (khi đó cả bundle là output hợp lệ của cùng generation).
- **Thứ tự tất định:** mọi map iteration phải sort trước khi ghi output/hash; merge kết quả worker theo đường dẫn chuẩn; số worker không có trong `BundleIdentity`.
- **Đường dẫn:** dùng path tương đối project đã chuẩn hóa; không đưa timestamp/absolute path/môi trường máy vào identity.

### 4.3 Contract chính (định nghĩa chi tiết ở R1)

- **`PreparedInputs`**
  - `SnapshotID`, project ID, invocation kind (`Preview`/`Publish`).
  - Danh sách file nguồn: path chuẩn hóa + sha256 + size.
  - `EditorGenDigest` (toàn bộ, gồm cả `editorSymbol`), `BuiltinSymbolDigest`, digest libraries/imports.
  - `DialectID`, toolchain/profile/registry descriptor.
  - Cờ `debug`, `optimize`, `seed` và các feature flag ảnh hưởng output.
- **`BundleIdentity`**
  - Hash canonical của toàn bộ trường ảnh hưởng output: `PreparedInputs` identity + producer name/version + compiler hash + schema/cache/validator version + dialect ID.
  - Không gồm: worker count, timing, absolute path, temp dir, log level.
- **`VerifiedBundle`**
  - Output files + digest; manifest; canonical graph/assembly; binding evidence (generation, symbol binding, owner/PropID map); validation verdict; producer metadata; diagnostics.
- **`CompilerBackend`**
  - `Compile(ctx, PreparedInputs) (VerifiedBundle, error)` + metadata (`Name/Version/Dialect`).
  - Stock adapter và emitter adapter cùng implement; wrapper không phân biệt bằng đường dữ liệu riêng.

### 4.4 Dialect descriptor

Mỗi compiler/Studio version là một descriptor dữ liệu:

```text
CompilerDialect {
  ID, compilerHash, version
  grammarVersion, parserVersion, schemaVersion
  wireSchemaDigest
  builtinSymbolDigest, librariesDigestPolicy
  implicitEnumValues            // thay cho việc spawn stock lúc runtime
  platformRules
  featureFlags                  // tuple, indexed update, partial, async, ...
  diagnosticMap
  abiProfile
}
```

- Emitter phải **không spawn compiler stock lúc runtime**. `elementprobe.go` cũ (probe enum literal ngầm định) được thay bằng bảng trong dialect descriptor, sinh offline từ oracle + fixture; stock chỉ còn là oracle trong test/lab.
- Dialect/ABI lạ hoặc diagnostic chưa hỗ trợ → fail-closed về route stock direct (ở wrapper) chứ không đoán.
- Grammar: pipeline tái tạo `.g4`/ATN từ `server_syntax.js` của extension (JS oracle) khi Studio/extension đổi; `grammarVersion` nằm trong cache key. Kiểm token stream + parse tree với JS oracle trên corpus + fixture lỗi.

### 4.5 Parser và hiệu năng

- Giữ ANTLR-generated Go parser làm baseline ban đầu (đã có trong lab) nhưng đặt sau interface `Parser` để thay thế.
- Parse song song theo file; giới hạn tổng worker toàn máy qua semaphore (tránh nhiều build đồng thời mở worker đè nhau).
- Khi profile vẫn cho thấy parse chiếm ~85–88% thời gian emitter, xem xét parser viết tay/source model compact + AST cache; chỉ làm sau khi đo lại, không đổi output.
- Validator chạy độc lập với emitter: đọc lại wire/schema và kiểm generation, owner/PropID, event/signature, manifest, dependency, proof.

---

## 5. Cache và incremental

### 5.1 Hai tầng vật lý, ba mức dữ liệu

| Tầng                            | Nội dung                                                | Key chính                                                | Chứa ID?                       |
| ------------------------------- | ------------------------------------------------------- | -------------------------------------------------------- | ------------------------------ |
| **L1 — parse/declaration**      | CST/AST hoặc declaration projection theo file (compact) | `sha256(file bytes)`, grammar/parser version, dialect ID | Không                          |
| **L2 — bound HIR** (sau khi đo) | HIR dùng SymbolRef theo dependency closure              | IR digest dependency, EditorGen/builtins/dialect digest  | Không                          |
| **L3 — exact bundle**           | Bundle output đầy đủ + manifest + binding/proof         | `BundleIdentity` đầy đủ, producer namespace + version    | Có (hợp lệ vì đúng generation) |

- L1/L2 nằm trong compiler/cache engine; L3 do cache coordinator quản lý như artifact store.
- Tương lai có thể có emit-fragment cache (IR digest + digest tập ID thực tế mà graph tham chiếu + profile/ABI); chỉ bật khi có test chứng minh không tái dùng ID cũ sai generation.
- **Không bao giờ** lưu `StringCollection.json` hoặc dữ liệu riêng của live editor vào cache. Cache chỉ chứa output của compiler + proof.

### 5.2 Nguyên tắc key và invalidation

Key phải đổi khi bất kỳ yếu tố nào sau đây đổi:

- Nội dung bất kỳ file nguồn (không tin mtime/size), đường dẫn chuẩn hóa (rename/move), thêm/xóa file, import/module.
- Toàn bộ `EditorGen` (gồm `editorSymbol`), `BuiltinSymbol`, libraries/registry/profile.
- Compiler hash/version (stock hoặc emitter), dialect/grammar/schema version.
- Validator version/cache format version.
- `debug`/`optimize`, seed, feature flags ảnh hưởng output.

Không đổi key vì: worker count, thời gian, thứ tự log, đường dẫn tuyệt đối máy, temp dir.

### 5.3 Coordinator, atomicity, verify

- Namespace producer: `stock/<hash>/<version>` và `emitter/<hash>/<version>`; **không serve chéo backend**.
- Ghi cache: stage file tạm cùng filesystem → ghi manifest → fsync/close → atomic rename; lỗi giữa chừng không để lại entry hợp lệ giả.
- Restore: verify digest archive → parse manifest → kiểm producer/identity → kiểm generation + evidence binding (owner/PropID/symbol) → mới trả HIT. Hỏng/tamper/stale → xóa hoặc bỏ qua entry, rebuild.
- Lock theo project để hai Studio/build đồng thời không ghi đè staging/cache; prune theo project/size; cache root mới tách hẳn cache cũ.
- Đo hiệu năng trước/sau: HIT wall, warm-edit wall, cold wall, peak RSS, số lần parse lại, renderer stall. Không tối ưu cảm tính: mọi thay đổi policy/worker/cache có benchmark + ghi evidence.

---

## 6. Wrapper và route

Wrapper `fcwrap` là adapter mỏng thay slot `fccompile_external.exe` của Studio:

1. Parse invocation/argv/env theo contract tương thích CLI của Studio.
2. Lock theo project; chụp snapshot input (source/EditorGen/profile/registry/flags) → `PreparedInputs`.
3. Route policy:
   - **Publish:** luôn stock direct (cho tới khi Track B3 package runtime gate xanh và có ADR mới).
   - **Preview:** emitter nếu dialect hỗ trợ + cache/verify OK; ngược lại hoặc lỗi bất ngờ → **fallback stock direct**.
4. Gọi backend/cache coordinator; stream output/exit code; ghi telemetry JSONL một schema chung (route, reason, sizes, timing, producer/version).
5. Không chứa merge-serve/stub/parallel-iso/remap legacy. Nếu cần fallback, gọi stock direct.

Cutover an toàn:

- **Shadow mode:** binary cũ vẫn phục vụ Studio; binary mới quan sát/log quyết định + diff.
- **Pilot:** 1 project (allowlist) dùng emitter cho Preview; theo dõi log, Run Game smoke.
- **Preview default** cho allowlist → mở rộng; luôn rollback được bằng cách pin binary cũ trong release manifest.
- Kiểm tra: không trộn output stock/emitter trong cùng generation; `StringCollection` không bị cache hóa; exit code/output tree khớp contract.

---

## 7. Wrapper ↔ ASAR ↔ track phụ

- `asar/` (Node/TS) là unit riêng: specs JSON, loader, runtime modules inject vào Studio. Không viết lại trong track compiler.
- Trong repo cũ, sidecar hook `phase310-preview`/`.phase310-cache` chỉ là bridge tạm. Khi wrapper mới tự route Preview sang emitter, bridge này được gỡ khỏi hot path; ASAR patch khác giữ pin độc lập.
- `patchmod/`, `devtools/` (fc-format/fclint), WASM/thí nghiệm để ở Track B; không chặn R0–R5.
- `tools/fc-format` hiện tại nằm trong project game (`PlantsVsZombiesFCC/tools/fc-format`) do bạn tự viết, không vướng bản quyền. Giữ nguyên đến khi có grammar/CST từ compiler; 10% edge case ghi thành backlog Track B5.

---

## 8. Oracle, REA/Ghidra và quy trình khi "cảm giác thiếu/sai"

Khi hành vi không rõ hoặc diff thất bại, **không đoán**:

1. Tìm trong docs/tests/repo cũ.
2. Tạo fixture nhỏ, chạy stock compiler để quan sát (black-box), ghi lại output/lỗi.
3. Với grammar: dùng JS oracle `server_syntax.js` (ATN/token/parse tree).
4. Với binary: REA static trước (`inspect_go_binary`, PE imports, pclntab symbols, strings, cross-reference).
5. Chỉ khi cần: Ghidra headless/decompile đúng hàm (allocator, platform rule, implicit enum, diagnostic, schema field).
6. Kết luận phải biến thành: fixture nhỏ + test + cập nhật dialect/contract/ADR + dòng trong `memory/EVIDENCE.md`.

Kỷ luật:

- Ghi rõ SHA binary/extension, ngày, câu hỏi, lệnh/evidence ID, kết luận. Log/artifact lớn để ngoài Git (`evidence/`).
- Không copy mã decompile vào production; chỉ dùng để hiểu hành vi rồi tự viết + test.
- Pin oracle: OB56 `fccompile_external_OB56.exe` SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (1.14.0, Go 1.21.13, `trimpath`, không có flag parallel/incremental). Ghi lại hash mỗi lần dùng.
- Ghidra đã cài trên máy (`D:\Program Files\ghidra_12.2_PUBLIC`, 12.2; khai báo qua `GHIDRA_INSTALL_DIR` trong user env và `~/.config/opencode/opencode.jsonc`); startup lần đầu có thể chậm, ưu tiên REA/pclntab trước; đóng binary REA khi xong phiên.

---

## 9. Roadmap

### Track A — Compiler + cache + wrapper (trục chính)

| Phase                                            | Trách nhiệm chính                                                                                                                                                                                                               | Deliverables                                                                                                                                                                                                                      | Gate thoát                                                                                                                                                                                        |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **R0. Bootstrap + docs**                         | Đóng băng repo cũ; dựng monorepo/tooling/CI; viết plan/contract/ADR; chốt oracle manifest                                                                                                                                       | Repo `craftland-toolchain`; `.gitattributes/.gitignore/.editorconfig`; `package.json`+lock; `go.work`; `crafttool` (bootstrap/doctor/verify); CI; `.agents/` plan/memory/archived; `docs/` khung; oracle/corpus manifest template | `crafttool verify` xanh; docs review; baseline oracle tái lập được; traceability v0                                                                                                               |
| **R1. Compiler core + contract + dialect**       | Hiện thực `contract`, `dialect`, `compwire` đơn nhất, snapshot, lexer/parser/index, HIR SymbolRef, allocator tất định, emit, validator độc lập; vertical slice synthetic end-to-end                                             | Package compiler thật trong `compiler/internal/...`; package `testdata/` fixture mini; dialect descriptor baseline (OB56/1.14.0); validator; `go test`/fuzz targets; differential harness khung                                   | 1 project mini compile ra bundle hợp lệ; parity canonical với stock trên fixture mini; reject-parity; 1/2/4 worker byte-identical; validator bắt lỗi âm; không spawn stock runtime                |
| **R2. Incremental + parallel + cache + wrapper** | L1 parse/declaration cache; parse song song + semaphore toàn máy; cache exact bundle + coordinator (namespace producer, atomic stage, verify, prune); wrapper mỏng + route + fallback stock direct; bỏ hẳn legacy merge/remap   | `compiler/internal/cache`; `wrapper/cmd/fcwrap`; L1/L3 cache; lock project; telemetry JSONL; test tamper/stale/cross-generation/cross-producer; benchmark warm-edit/HIT                                                           | PVZ/DigAPet/Bee-Swarm/Fish-it parity T2 trên corpus; sửa 1 file chỉ parse lại file đổi (đo được); HIT chính xác + fail-closed; 2 build đồng thời an toàn; wrapper fallback stock direct chạy được |
| **R2.5. Performance hardening + incremental L2** | Đo stage; single-pass encode/materialize; parallel validator; L1 index/toolchain cache; tách symbol/ID khỏi lowering + parallel lowering; stable IDs + L2 graph cache logic edit, fallback full fail-closed; L3 archive nếu cần | `PHASE-3-PERFORMANCE-INCREMENTAL.md`; profile evidence `E-007`; checkpoint A-low/A-big/A-hit/B1/B2; benchmark trước-sau                                                                                                           | Warm-edit logic mục tiêu ~0.5-2 s (mềm), full fallback nhanh hơn rõ; HIT ~0.3-0.6 s; deterministic 1/2/4/8 worker; corpus/PVZ parity xanh; fail-closed mutation/cache tests                       |
| **R3. Mở rộng differential + cutover Preview**   | Mutation/corpus mở rộng; shadow mode → pilot → Preview mặc định cho allowlist; rollback drill; T3 Studio/Run Game; Publish vẫn stock direct                                                                                     | Báo cáo parity đầy đủ; corpus manifest + mutation generator; shadow log/diff; release pin; runbook rollback                                                                                                                       | Shadow diff giải thích hết; Run Game smoke; spawn count không tăng; không trộn generation; rollback thử thật thành công; Publish vẫn stock direct                                                 |
| **R4. Tách unit phụ + ổn định**                  | Chuyển/hợp nhất ASAR specs/loader/runtime thành unit `asar/` độc lập; bổ sung `devtools/` (fc-format/lint v2) và `patchmod/` khi cần; lab giữ oracle/bench                                                                      | `asar/` + `devtools/` có toolchain/test riêng; release manifest pin chéo; CI path filter hoạt động                                                                                                                                | Mỗi unit verify độc lập; release manifest sinh tự động + kiểm hash; ASAR/compiler không còn trộn build                                                                                            |
| **R5. Tối ưu sâu + Publish gate**                | Profile lại parser/GC/emit/cache; tối ưu nếu còn nút cổ chai; hoàn thiện Track B3 để mở Publish nếu đạt; dọn dead code/tài liệu                                                                                                 | Benchmark trước/sau; tuning; cập nhật docs/ops/CHANGELOG; release pin                                                                                                                                                             | Toàn bộ `crafttool verify --tier release` xanh; Publish runtime gate xanh (nếu mở); không regression parity/hiệu năng                                                                             |
| **R6. Tự sinh EditorGenLib (cuối, optional)**    | Nghiên cứu format/ID của `EditorGenLib.fcc` + `EditorGenSymbol.json`; tự sinh từ EditorGen/Studio data hoặc project descriptor; comparator với bản Studio, fallback bản Studio nếu chưa chứng minh tương đương                  | Generator + comparator + fixture/corpus + tài liệu format/ID; diff log; fallback an toàn; ADR riêng                                                                                                                               | Sinh lại được cho PVZ/corpus với ID/semantics khớp tolerance đã định; compiler/parity/cache xanh; nếu không đạt thì giữ Studio-generated + ghi lý do                                              |

### Track B — ASAR / runtime / WASM / patchmod / devtools (làm sau hoặc song song có kiểm soát)

Không chặn Track A; mỗi mục có gate riêng:

- **B0 — Inventory & đóng băng ASAR:** liệt kê specs/loader/runtime candidate + hash; baseline test harness.
- **B1 — Loader/runtime parity:** test tái lập loader/startup-cache/UI yield trên Studio thật; chỉ sửa khi có evidence.
- **B2 — Atlas/texture/PVR:** tận dụng số đo OB56, xử lý tranh chấp pool PVR/disk/CPU, profiler; không đưa vào compiler.
- **B3 — Publish package runtime gate:** material/texture/animation/prefab/scene trên client thật — điều kiện bắt buộc trước khi cho emitter dùng Publish.
- **B4 — WASM:** chỉ thí nghiệm trong `lab/wasm` khi có WABT/REA; không production nếu chưa có ADR.
- **B5 — Devtools:** hợp nhất grammar/dialect/CST với `fc-format`/`fclint`; dùng corpus để đóng 10% edge case còn lại; VS Code extension; port sang `devtools/` khi ổn định.

---

## 10. Rủi ro và biện pháp

| Rủi ro                                     | Biện pháp                                                                                                                 |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| Emitter lệch hành vi stock ở edge case     | Differential T2 bắt buộc trước khi promote dialect; fail-closed fallback stock direct; fixture mini hóa mọi lỗi           |
| Cache trả HIT sai generation               | Key đầy đủ + verify archive/generation/binding/proof; namespace producer; test âm bắt buộc; không chứa `StringCollection` |
| Worker/parallel làm output khác nhau       | Mọi merge/hash sort chuẩn; test 1/2/4/8 worker; worker count không vào key                                                |
| Wrapper lại phình to                       | Boundary CI + review: wrapper không chứa thuật toán compiler/cache; route policy bảng nhỏ; fallback stock direct          |
| Trộn trách nhiệm ASAR/compiler như repo cũ | Monorepo unit riêng; CI path filter; không import chéo; release manifest pin hash                                         |
| Tối ưu cảm tính                            | Đo trước/sau, evidence ngoài Git, benchmark gate; chỉ đổi khi có số                                                       |
| REA/Ghidra tốn thời gian hoặc bị hiểu nhầm | Ưu tiên black-box oracle + static REA; Ghidra đúng hàm; ghi evidence; không copy code                                     |
| Không có corpus/stock trên CI              | T1 chạy CI; T2/T3 chạy local/nightly/release với manifest hash và hướng dẫn tái lập                                       |

---

## 11. Quyết định mở (sẽ chốt khi tới phase)

1. `wrapper` dùng chung Go module với `compiler` hay module riêng trong `go.work`? (mặc định: module riêng, chỉ import `compiler/contract` + API backend).
2. Có cần backend process tách riêng (`fcbackend`) ngay R2 hay dùng library gọi trực tiếp trước? (mặc định: library trước, tách process khi cần cô lập crash/bộ nhớ).
3. Storage format chính xác cho L1/L2 cache (JSON/binary/gob custom) — chốt ở R2 sau khi benchmark kích thước/tốc độ.
4. Thời điểm bật L2/L3 emit-fragment cache — đã chốt ở R2.5: L2 per-graph cache chỉ bật sau stable symbol IDs + gate fail-closed (`PHASE-3-PERFORMANCE-INCREMENTAL.md`); không cache ID/slot xuyên generation.
5. Có đưa `asar/` vào cùng `package.json` root workspace hay package riêng hoàn toàn? (mặc định: package riêng trong `asar/`).
6. Ngưỡng hiệu năng cụ thể cho warm-edit/HIT/renderer stall — chốt sau khi đo baseline R2: baseline PVZ cold ~20.9 s, warm-edit ~14.9 s, HIT ổn định ~0.5-0.6 s, full stock cũ ~84-90 s; mục tiêu R2.5 ghi trong phase file.
7. Parameterized/CLI và Track B — làm có chọn lọc: CLI/parameterization phục vụ wrapper/ops/tests, không phình wrapper; Track B (ASAR/loader/devtools/Publish gate) sau khi Preview cutover ổn định, WASM chỉ lab + ADR.

---

## 12. Tham chiếu

- [`TEST-PLAN.md`](TEST-PLAN.md)
- [`TRACEABILITY.md`](TRACEABILITY.md)
- [`../memory/DECISIONS.md`](../memory/DECISIONS.md)
- [`../memory/GLOSSARY.md`](../memory/GLOSSARY.md)
- [`../memory/CONTEXT.md`](../memory/CONTEXT.md)
- [`../memory/EVIDENCE.md`](../memory/EVIDENCE.md)
- [`../archived/OLD-REPO.md`](../archived/OLD-REPO.md)
