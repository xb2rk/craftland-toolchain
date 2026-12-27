# Compiler v2 — Clean-Room Big-Bang Master Plan

> **For agentic workers:** REQUIRED SUB-SKILL: `core-rewrite-guard` + `writing-plans`. Mỗi phase có file `PHASE-*.md` task-level riêng; đọc `AGENTS.md`, `.agents/REFERENCES.md`, `.agents/memory/DEBT.md` trước khi code.

**Goal:** Xây `compiler-v2/` từ nền trắng với contract typed, single-read, cache có quota, core thuần theo phase và tài liệu WHY/HOW đầy đủ; giữ `compiler/` (V1) chạy song song làm baseline/fallback rồi thay thế ở cutover.

**Architecture:** Một `Generation` bất biến duy nhất (descriptor data + toolchain snapshot + interner + codec) đi xuyên pipeline thuần `source → lexer/parser → AST → resolve → bind → IR → alloc(freeze) → emit → validate`; IO chỉ ở `source`/`toolchain`/`blobstore`, env chỉ ở adapter. Không `map[string][]any`, không CST/diag chuỗi, không dual-path bên trong `compiler-v2`.

**Tech Stack:** Go 1.27.5 stdlib-only; module `craftland/compiler-v2` thêm vào `go.work` cạnh `craftland/compiler` và `craftland/tools`; Node 24/prettier cho docs; stock `fccompile.exe` làm oracle parity.

**Spec:** `AGENTS.md`, `.agents/REFERENCES.md`, `docs/ARCHITECTURE.md`, `docs/REFERENCE-INDEX.json`, **`project.fc-format/docs/GRAMMAR.md` (1066 dòng — single source of truth cho FC grammar)**, `compiler/internal/parser/grammar/{FCGParser.g4,FCGLexer.g4}` (đối chiếu OB56), `docs/compiler-audit-a0.md` (audit nền V1), `docs/OB56-COMPILER-REWRITE-SPEC.md` (luật wire/ABI đã probe).

## Global Constraints

- Module: `craftland/compiler-v2`, stdlib-only; `go.work` gồm `./compiler`, `./compiler-v2`, `./tools`.
- Chỉ giữ external contracts: Studio slot argv/env (`FCC_*`), wire + `ScriptManifest.json` canonical-parity với stock, tính tất định theo worker count. Publish/Build luôn stock-direct.
- **LUẬT SPEC-FIRST (D-059):** trước khi viết lexer/parser/bind phải trích đặc tả từ `GRAMMAR.md` + `*.g4` và dựng `matrix.json` + oracle. **Cấm dùng corpus làm debugger test→vá lặp**; rule chưa có bằng chứng → `DiagUnsupportedFeature` kèm số rule + `DEBT.md`. "Có file plan" chưa đủ: plan phải có bảng quyết định và expected matrix.
- Mọi phase phải có **test core + edge + chống false positive chất lượng** (không ép tỉ lệ coverage theo package) + `-race` + parity/bench có số trước-sau.
- Cấm trong core `compiler-v2`: `map[string][]any`, `map[int][]any`, `os.ReadFile`, `os.Getenv`, `os.Stat`, goroutine nội bộ, `fmt` trong hash, TypeText suy nghĩa, comment khảo cổ, thư mục `shared/`/`util/`.
- Mọi cache đi qua một `BlobStore` duy nhất dưới `CachePolicy` có quota; cấm `O_APPEND` không rotate, cấm `fsync` trên dữ liệu rebuildable.
- Ưu tiên: `bảo trì > đúng có bằng chứng > mở rộng > tối ưu có đo > tốc độ viết code`. Regression >5% không lý do ghi trong commit = chặn merge.
- Đơn vị công việc = **thay package + xóa cũ trong cùng increment**; test đỏ ở boundary mới trước; mỗi commit revert độc lập được.
- Nợ hoãn chỉ tồn tại dưới dạng `IDPolicy`/`DebtFlags` tập trung + entry `.agents/memory/DEBT.md` kèm test khóa; cấm hardcode project/graph/ID.
- REA/Ghidra timeout 60 phút khi probe bế tắc (trigger ở `AGENTS.md`); clean-room, không copy decompile vào production.

## Review Focus (input/failure modes dễ gây lỗi nhất)

1. **Identity & ID space nhầm lẫn** (mirror vs EditorGen vs allocator): test parity assembly/graph có đủ 3 miền ID ở Phase 1 (wire) + Phase 4 (alloc).
2. **Cache phình không giới hạn / xóa nhầm entry đang dùng**: `TestCacheBoundedAfterNIdentityChanges`, `TestPruneSkipsRecentAndLocked`, `TestAllLayersPrunedIncludingLogs` (Phase 0.5 + Phase 6).
3. **EditorGen drift giữa load và compile / file đổi cùng size+mtime**: `TestPinnedBytesAfterDiskMutation`, `TestFingerprintChangesOnSameSizeMtime` (Phase 2).
4. **luật NLSEMI / generic-vs-comparison / multiline string**: golden AST + fuzz lexer/parser + differential inventory trên 48 `.fcc` và project thật (Phase 3).
5. **Wire field presence/order, operand role, enum carrier boxing**: canonical parity + raw field assertion + compwire roundtrip fuzz (Phase 5).
6. **Windows path case-fold, trùng basename, hardlink đang mở khi prune**: unit + concurrency/race gate (Phase 2 + 6).

## Hợp đồng typed nền (chốt ở Phase 1, không đổi nghĩa sau này)

```go
// contract (leaf)
type FileID uint32; type SymbolID uint64; type CarrierID uint16
type Opcode uint32; type FieldNo uint32; type Phase uint8; type DiagCode uint16
type Span struct { File FileID; Start, End uint32 }
type Diagnostic struct { Code DiagCode; Severity Severity; Phase Phase; Span Span; Message string }

type FieldValue interface{ isFieldValue() } // sealed; concrete: IntVal, FloatVal, StrVal, BytesVal, MsgVal, ListVal
type Field struct { No FieldNo; Value FieldValue }
type WireMessage struct { Schema SchemaID; Fields []Field } // sorted by No; unknown preserved verbatim

type ParseUnit struct { File FileID; AST *ast.File; Diags []Diagnostic }
type ResolvedUnit struct { Unit ParseUnit; Symbols []SymbolRef; Imports []ImportRef }
type BoundGraph struct { IR *GraphIR; Facts Facts; Diags []Diagnostic }
type AllocTable struct { Symbols []SymbolBinding; Slots []Slot }
type Artifact struct { Kind ArtifactKind; Path string; Bytes []byte }
type Bundle struct { Identity Identity; Proof Proof; Artifacts []Artifact }

type Descriptor struct { ProfileHash Hash256; Opcodes OpcodeTable; Carriers []CarrierSpec; WireSchemas []WireSchemaDef; Capabilities FeatureSet; Roles []RoleSpec; ImplicitEnums Hash256 }
type Generation struct { Desc Descriptor; Toolchain ToolchainSnapshot; Interner SymbolInterner; Codec WireCodec }
type CachePolicy struct { MaxBytes int64; MinFreeDisk int64; MaxAge time.Duration; RecentUseGrace time.Duration; LogMaxBytes int64; LogMaxFiles int; PruneAsync bool }
```

Bề mặt public: `Session{LoadSession(Config), Compile(CompileRequest)}`, `BlobStore`, `CompilerBackend` (slot). `Config` bất biến sau `Validate()`.

## Cấu trúc `compiler-v2/`

```
contract/ diag/ config/ dialect/(+data/)          # leaf, typed
source/ toolchain/                                # IO biên, single-read -> Generation
lexer/ parser/ ast/ resolve/                      # frontend thuần
ir/ bind/ alloc/                                  # bind/lower/ID thuần
compwire/ emit/ validate/                         # wire thuần + validator độc lập
blobstore/ cache/                                 # một envelope + quota gộp
session/ studiowrap/ cmd/ testenv/ testdata/
```

DAG khóa bằng `archguard`: `contract/config/diag/dialect` leaf; core không IO/env; `validate` không import `emit`/`bind`; parallelism chỉ ở driver per-file, merge sort canonical.

## Roadmap tuần tự

| Phase         | Mục tiêu / deliverable                                                                                                                              | Gate                                                                                                                                |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| **0**         | Chốt oracle pin 1.14.0 vs 1.14.1; `doctor` kiểm reference registry; baseline đã đo (E-052)                                                          | parity corpus + PVZ với stock được pin fail-closed; `verify` OK                                                                     |
| **0.5**       | Cache containment trên V1: `CachePolicy` gộp, dọn legacy `bundles/`+`l1/`, auto-prune async, rotate log, bỏ fsync/touch-on-read                     | 1.8 GB → ≤ quota; bounded/rotation/concurrency tests; bench không regress                                                           |
| **1**         | `compiler-v2/` typed foundation: `contract`, `diag`, `config`, `dialect`, archguard, `go.work`                                                      | identity determinism, descriptor fail-closed, guard cấm stringly                                                                    |
| **2**         | `source.Manager` + `toolchain.Load` → `Generation` (single-read)                                                                                    | đếm lần đọc = 1/file; cold ≥50% better so 81.4 ms / 61.9 MB / 456k allocs                                                           |
| **1.2**       | Hardening P0/P1 Phase 1–2 theo audit E-056 (`PHASE-1.2-HARDENING.md`) — **DONE (E-057)**                                                            | core+edge+false-positive tests; semantic EditorGen digest; Config thuần; SchemaSet; ADR D-061                                       |
| **3.0**       | Trích `GRAMMAR.md` + `*.g4` + token survey → `PHASE-3-GRAMMAR-DECISIONS.md` — **PLANNED**                                                           | mọi rule/ambiguity có `G-xxx` + evidence + fixture; không ô TBD                                                                     |
| **3.1**       | Oracle test-only + `matrix.json` expected accept/reject + rule inventory — **PLANNED**                                                              | 301 corpus + 48 `.fcc` + 315 PVZ + core/edge tự viết có expected đã pin                                                             |
| **3.2 / 3.3** | Option A (E-060) **đã thay xong** bằng Hướng 2 (`PHASE-3.3-EXPLICIT-HAND-PARSER.md`, E-063: rule-per-function kiểu V1, Option A xóa cùng increment) | **382/382 + 124/124 rule**, differential V1 506 file/probes, fuzz 30s, `-race`; bench `0.240 s / 74.3 MB / 407.5k allocs` (< E-060) |
| **4**         | `ir` + `bind` + `alloc` (big-bang chính), `Facts` thuộc bind, nợ fail-closed                                                                        | corpus tự viết + parity stock (corpus/PVZ/fish-it), mutation/reject, determinism 1/2/4/8, core+edge tests                           |
| **5**         | `compwire` + `emit` + `validate` độc lập                                                                                                            | canonical parity, byte determinism, compwire fuzz, L2 hit/miss                                                                      |
| **6**         | `blobstore`/`cache` quota + L3 lock-free/hardlink + `Session` + `studiowrap`/CLI                                                                    | cache corrupt/concurrent/lock-reclaim, slot trial bản copy, telemetry route                                                         |
| **7**         | Test hardening + perf đo trước/sau + **cutover** (xoá `compiler/` hoặc chuyển archived, `compiler-v2` → `compiler`)                                 | parity toàn project có EditorGen, `verify` + CI parity/bench/cache-budget, grep nợ sạch                                             |

## Chiến lược test (tự viết core + edge + test-data)

- Unit in-package mỗi layer: **core + edge + chống false positive chất lượng** (không ép % coverage); `testenv` duy nhất; fixture nhỏ tự viết trong `compiler-v2/testdata/`; corpus lớn để ngoài Git (`corpus/manifest.json`).
- Edge: file rỗng, BOM/UTF-8, comment EOF, multiline/raw string, deep nesting, literal biên/âm, nil cast, alias cycle, enum mixed carrier, int64/BigFloat, out chưa gán, duplicate event, readonly assign, missing import, case-fold/trùng basename, EditorGen drift, same size+mtime, cache corrupt/concurrent, lock sau crash, bad argv/rollback, worker 1/2/4/8 cùng bytes.
- Fuzz 30s: lexer, parser, compwire roundtrip, identity encoding. Mutation full `FC_TEST_MUTATION_FULL=1`. `-race` ở mọi gate song song.
- Bench: cold/warm/pinned/project đối chiếu `E-052`; regression >5% chặn merge.

## Quy tắc nợ & escalation

- Xem `.agents/memory/DEBT.md`. Nợ tiêu biểu: DEBT-001 fixed ID, DEBT-002 pin 1.14.1, DEBT-003 cache phình (đóng E-053), DEBT-004 corpus parity path, DEBT-005 scope fallback/chưa probe, DEBT-007 grammar rule coverage, DEBT-008..011 hardening Phase 1–2.
- Mỗi nợ: policy tập trung + test khóa + trigger mở lại; không "tạm thời vô hạn"; ở Phase 7 mọi P0 phải đóng hoặc được chủ repo duyệt chấp nhận.
- REA/Ghidra: leo bậc fixture → staged dump + REA static → Ghidra 60 phút khi trigger; raw ngoài Git, clean-room.

## Self-review

Phủ đủ các yêu cầu đã chốt với chủ repo: big-bang clean-room trong `compiler-v2` (không dùng `compiler2` archived), V1 song song làm baseline, contract typed không stringly, single-read 3→1 có số, cache bounded, test core+edge tự viết, docs WHY/HOW + reference index, nợ fixed ID có policy, REA/Ghidra có trigger. Không hạng mục nào chưa có phase/test sở hữu.
