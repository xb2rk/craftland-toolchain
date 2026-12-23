# Compiler V2 — Rewrite Plan (đợt 2, từ nền trắng)

- **Ngày:** 2026-12-24
- **Trạng thái:** Active — branch `feat/compiler-v2`. V1 (`compiler/`) **đóng băng**: không tính năng mới, chỉ bugfix chặn đường (publish safety) khi thực sự cần. Mọi phát triển compiler mới diễn ra trong `compiler2/`.
- **Quan hệ với các plan cũ:** thay thế toàn bộ hướng R1–R8 dang dở của plan ngoài repo (`~/.opencode/plan/2026-12-23-stocklike-compiler-refactor-plan.md`); `PHASE-4-COMPILER-V2-PLAN.md` / `ROADMAP-COMPILER-V2.md` là đợt V2 cũ (landing 2026-12-22, D-047..D-052) — tên gọi trùng nhưng khác đợt, không nhầm lẫn. Audit nền: `docs/compiler-audit-a0.md`. Luật thực thi: `AGENTS.md` (root) + skill `core-rewrite-guard`.
- **Người dùng duy nhất** là chủ repo (phát triển + test): **không** shim/facade tương thích ngược nào. Cái duy nhất phải tương thích là định dạng Studio nhìn thấy (wire protobuf + `ScriptManifest.json` theo chuẩn stock) và env contract với `asar/`.

## 1. Mục tiêu & nguyên tắc

1. **Đập đi xây lại từ lõi**, không vá trên representation của v1. Chỉ giữ: (a) bằng chứng hành vi (corpus/golden/probe/test — đối chiếu với *stock*, không đối chiếu với v1), (b) các quyết định thiết kế đã đúng được chứng minh ở v1 (single-read, Session pin, allocator tất định, L3 lock-free publish + hardlink output, stat fast-identity) — dưới dạng *thiết kế*, viết lại code.
2. **Một `Generation` object duy nhất** (descriptor + opcode table + carrier registry + toolchain snapshot) tạo một lần khi load; truyền như một field. Cấm nhồi attribute rời vào nhiều struct.
3. **Tri thức một đời compiler là data pin hash** trong dialect descriptor: profile hashes, opcode table, carrier pins (đầy đủ tập type được đối xử đặc biệt), generics tags, wire schema, roles, features, implicit enums (file riêng có provenance). Thêm đời mới = thêm data + fixtures.
4. **Lõi thuần theo phase**: `source → lexer/parser → AST → resolve → bind → IR → alloc(freeze) → emit → validate`. Chỉ `source`/`toolchain` đọc đĩa. Parser thuần (không IO/cache). Cache là storage content-addressed *dưới* parser.
5. **Config một chỗ**: một struct `config.Config` bất biến sau `Validate()`; env/flags chỉ được đọc ở adapter (`cmd`, slot wrapper) rồi điền vào Config. Lõi không `os.Getenv` (có guard test).
6. **Interface ít, đặt ở phía tiêu thụ:** seam thật sự cần là `BlobStore` (đĩa/in-memory) và biên filesystem ở đầu vào. Còn lại struct cụ thể. Không facade nhiều tầng.
7. **Goroutine được phép và khuyến khích khi có đo lường:** song song hoá ở driver theo file/stage độc lập, worker count có chặn, merge theo thứ tự canonical nên output không phụ thuộc worker count; mọi đường song song phải có test determinism (1/2/4/8 workers → cùng bytes) và race-detector ở gate. Tối ưu bằng song song hoá hay bằng giảm alloc đều phải có số trước/sau.
8. **Comment viết *why/invariant*** (chuẩn `AGENTS.md`); lịch sử vào git/ADR (`DECISIONS.md`), không vào comment.

## 2. Layout đích (`compiler2/`, module `craftland/compiler2`)

```
compiler2/
  go.mod
  cmd/fccompiler/          adapter duy nhất đọc env/argv (slot + dev + daemon client sau này)
  internal/
    config/                Config thuần dữ liệu + Validate
    contract/              identity (canonical binary hashing), proof, Diagnostic có Span, bundle
    dialect/ (+data/)      descriptor v2 + registry + embedded data, implicit enums tách file riêng
    source/                single-read Manager + stat fingerprint
    toolchain/             harvest một lần: mirror/.fcc/EditorGen -> Generation (registry+builtin+editor)
    lexer/ parser/ ast/    frontend thuần: token(span) -> typed AST
    resolve/               symbol index + interning + DeclKind + TypeRef đã resolve
    bind/ ir/ alloc/       binder/lowering trên AST; allocator thuật toán giữ nguyên, API viết lại
    emit/ validate/ compwire/
    blobstore/ cache/      một content-addressed store; L3 giữ thư mục file lock-free
    compiler/              Session API + orchestration (package lõi công khai trong module)
    studiowrap/ daemon/    slot adapter mỏng, env contract versioned, daemon tuỳ chọn
    testenv/               hạ tầng test dùng chung (duy nhất)
```

Luật DAG: `config/contract/source/dialect` là leaf (stdlib-only, không import lẫn nhau trừ `contract` không import gì nội bộ); `toolchain` import `source+dialect+lexer/parser/ast` mức tối thiểu cần; `bind/emit` không đọc đĩa; `validate` không import `emit/bind`; `cmd/studiowrap` là nơi duy nhất chạm `os.Getenv`/argv của Studio. Guard test khoá DAG này ngay từ V0.

## 3. Các mốc thực thi (mỗi mốc: test đỏ → thay thế → gate → commit revert được)

### V0 — Nền: module, config, contract, dialect data, source, test harness
- `go.mod` + `go.work`; `config` (struct + Validate + defaults, không env); `contract` mới (identity bằng canonical binary encoding có domain-separation, `Diagnostic{Span,Code}`, proof); `dialect` descriptor v2 với `Opcodes/CarrierPins/GenericsTags/WireSchema` và validate fail-closed; data OB56 nạp từ bản sao của v1 `profiles.json` (tách `ImplicitEnumValues` thành file riêng có provenance ở V0 hoặc V1 — chốt trong task, không để lẫn); `source.Manager` viết mới theo thiết kế đã chứng minh; `testenv` tối thiểu (RepoRoot/FixtureRoot/CorpusRoot, temp project builder).
- Gate: unit tests của từng package xanh; identity determinism (cùng input → cùng key, đổi từng field → key đổi); dialect validate reject descriptor thiếu opcode/pin/tag.

### V1 — Toolchain harvest một lần + `Generation`
- Package `toolchain`: đọc toolchain (hash exe + `.fcc` + mirror + meta) và EditorGen (từ `source.Manager` bytes) đúng một lần, dựng `Generation` gồm descriptor đã resolve, opcode table, carrier registry, builtin index, editor snapshot, roles, semantic digest. `FindProp` O(1).
- Gate: test đếm lần đọc = 1/file; semantic digest khớp với cách tính của v1 trên cùng fixture (đây là *bằng chứng* được giữ, không phải tương thích code); benchmark harvest cold so với baseline v1 84ms/62MB — mục tiêu giảm ≥50%.

### V2 — Frontend: lexer + parser → AST + resolve
- Lexer thuần token+span; parser recursive-descent sinh typed AST, giữ ngữ nghĩa follow-set/generic-retry; lỗi parse là diagnostic có span. `resolve` dựng symbol index (origin/module/kind/owner/site), interning, `DeclKind`, `TypeRef` đã resolve.
- Spike equivalence: inventory decl/import/signature trên corpus phải khớp với golden inventory trích từ stock/v1-tests trước khi xoá bất cứ cầu nối nào.
- Gate: golden AST trên corpus; fuzz lexer/parser; benchmark index trên project thật không regression >5% so baseline (`docs/perf-baseline.md`).

### V3 — Bind + alloc + IR
- Binder/lowering trên AST theo luật đã pin trong `docs/OB56-COMPILER-REWRITE-SPEC.md` §3 (mỗi luật một fixture), diagnostics qua `diag.Collector`; allocator giữ thuật toán, tách facts khỏi vòng đời allocator.
- Gate: hermetic compile → golden; mutation/reject parity với stock; determinism ma trận worker×cache.

### V4 — Emit + validate + compwire
- `emit` tách trách nhiệm ngay từ đầu (assembly/graph/manifest/l2key một bộ serialize duy nhất); `compwire` schema đăng ký theo WireSchema ID trong `Generation` (không global state — schema đi theo Generation); `validate` độc lập đọc wire+descriptor.
- Gate: parity corpus canonical-equal với stock; golden byte-compare hermetic; L2 hit/miss matrix.

### V5 — Storage + backend Session + slot adapter
- `blobstore` một định dạng envelope, không fsync, verify khi đọc; L3 giữ lock-free publish + hardlink output; `compiler.Session` là API duy nhất; `studiowrap` mỏng: route theo env contract (`FCC_BUILD_KIND`, `FCC_PROTOCOL_VERSION`, `FCC_EDITORGEN_READY` — tài liệu hoá ở `asar/docs/COMPILER-ENV-CONTRACT.md`), lock project, fallback stock fail-closed.
- Gate: cache corruption/concurrent tests; slot trial trên **bản copy** Studio: Preview cold/L3-hit/warm-edit + Publish stock-direct + rollback mode off. Chốt số hiệu năng ở đây (mục 5).

### V6 — Daemon (tuỳ chọn, mặc định tắt)
- Session sống qua pipe JSON v1 như thiết kế cũ; recheck fingerprint trước mỗi request; lỗi giao thức → rớt xuống one-shot. Chỉ làm khi V5 ổn định và có đo lường nhu cầu.

### V7 — Cutover & dọn dẹp
- Thay binary slot bằng v2 khi đạt toàn bộ điều kiện mục 5; xoá `compiler/` v1 trong một commit; đổi tên thư mục/module cuối nếu muốn (`compiler2` → `compiler`, module `craftland/compiler`) bằng mechanical rewrite có test kèm; `lab/antlr-oracle` hết hạn khi AST tự qua equiv dài hạn thì hạ xuống lưu trữ.

## 4. Chiến lược test (port + bổ sung, là sản phẩm)

- **Port trước, viết thêm sau:** harness (`testenv`) → hermetic → parity corpus → mutation → project matrix. Mỗi lớp port xong là gate cho lớp code tương ứng.
- **Edge-case phải có:** EditorGen drift giữa load/compile; sửa file cùng size+mtime; cache corrupt đồng thời đa process; giữ lock bởi tiến trình đã chết; Publish/Build routing ở mọi biến thể nhãn; path case-fold Windows và import trùng basename; source UTF-8/BOM; graph rỗng; project thiếu EditorGen; daemon chết giữa request; file lớn đơn lẻ (benchmark riêng cho file >1MB).
- **Ma trận bắt buộc:** determinism (workers × cache state), parity (corpus đầy đủ ở gate cuối mỗi V, mutation full ở V3+), perf (hermetic + pinned + project thật; ngưỡng chặn regression >5% không lý do).
- **Architecture guards:** DAG import, cấm `os.Getenv` trong lõi, cấm `os.ReadFile` ngoài `source/toolchain`, cấm literal type-ID/opcode ngoài data+test đối chiếu, binary production không chứa ANTLR, cấm thư mục `shared/util`.
- **Fuzz:** lexer, parser, AST lowering equivalence, compwire, identity encoding.

## 5. Điều kiện cutover (đo trên máy này, project thật)

1. Parity: corpus 28/28 canonical-equal với stock; mutation full xanh; project matrix (mọi project có EditorGen) canonical-equal ở Preview; Publish/Build stock-direct có bằng chứng trial.
2. Hiệu năng so baseline `docs/perf-baseline.md`: cold không chậm hơn 5% trên bất kỳ project nào (mục tiêu nhanh hơn nhờ single-harvest); L3-hit phần compiler <300ms; warm-edit 1 graph trúng L2.
3. Slot trial trên bản copy: Preview cold/hit/warm-edit + rollback đều đúng, telemetry phân biệt được route.
4. `crafttool verify` xanh trên branch; v1 chỉ bị xoá sau khi cả 4 điều kiện trên có số ghi trong `docs/perf-baseline.md`.

## 6. Đường Rust (quyết định sau, seam từ bây giờ)

Các package `lexer/parser/ast/bind` thiết kế thuần (không I/O, không goroutine nội bộ, dữ liệu biên serialize được) để hot spot trích sang Rust sau này qua thư viện tĩnh (cgo) hoặc tiến trình con giao thức versioned — quyết định bằng profile thật ở V5/V6, không tiền định. Frontend Go (adapter/cache/daemon) giữ nguyên.

## 7. Rủi ro chính & khống chế

- Parity âm thầm lệch stock: harness so-stock từ V4, không so với v1.
- AST thiết kế quá tay: chốt API bằng equivalence inventory ở V2 trước khi bind tiêu thụ.
- Drift về vá (bệnh cũ): luật ở `AGENTS.md` + skill `core-rewrite-guard` + guards cơ khí; lệch plan phải sửa plan trước.
- Thời gian: feature-freeze — v2 chỉ ngang tính năng stock + cải tiến đã đo, không thêm tính năng ngôn ngữ mới.

## 8. Decision log

- D-054 (bổ sung trong `DECISIONS.md` cùng đợt): V2 đợt 2 — đóng băng v1, dựng `compiler2/` từ nền trắng trên branch `feat/compiler-v2`; không shim tương thích; cutover theo mục 5 rồi mới xoá v1.
