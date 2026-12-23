# compiler

Go module `craftland/compiler` — trái tim của toolchain: compiler FCG tất định, dialect descriptor, parser/index, symbolic HIR, allocator, emit, validator độc lập và cache engine (L1/L2/L3).

- **Trạng thái:** R2 core + R2.5 B1 + P2 + P3 code + P4 increment 1/2 hoàn thành (R1 core + L1/L2/L3 cache + public backend/contract + wrapper mỏng; P2 parameterized CLI; P3 canonical parity comparator `backend.CompareOutputs` dùng chung T2 + wrapper shadow; P4 mutation/reject parity + generic type model/operand roles/enum carrier/event witness). Đợt refactor V2 (D-047..D-052) hoàn tất: pipeline tách theo stage package, `GeneratorVersion` bump một lần lên `0.2.0-v2` tại landing (V2-6), `SchemaVersion` giữ `ob56-wire-1`. Binary thống nhất `fccompiler` (slot+dev một binary, ANTLR chỉ còn oracle cho parser tay) + `crafttool bundle/install` hoàn thiện export (E-048). Tiếp theo: T3 Studio thủ công, P5 Track B, P6 optional.
- **Stack:** Go 1.27.5, stdlib-only.
- **Boundary:** chỉ import stdlib + package nội bộ `craftland/compiler/...`; không biết argv/env Studio; không chứa JS; không gọi compiler stock lúc runtime.

## Layout hiện tại

```text
compiler/
├─ contract/                  # public leaf: PreparedInputs, BundleIdentity, VerifiedBundle, Proof, CompilerBackend
├─ backend/                   # public API cho wrapper: LoadInputs + Backend adapter + CompareOutputs/canonical parity implementation (V2-4c)
├─ cache/                     # L3 exact-bundle store: Open/Get/Put/Stats/Prune/Clean, verify/proof/namespace
├─ cmd/fccompiler/            # binary thống nhất: slot Studio (argv -i/-o/-e/-s/-g/-bnd) + dev CLI (flag > FC_BACKEND_* > default)
├─ cmd/fccache/               # CLI quản lý L3 cache: stats/clean/prune
├─ testdata/
│  ├─ fixtures/{mini,invalid,invalid-event-conflict,invalid-component-dup,enums}/Assets/*.{fcg,fcc}
│  ├─ toolchain/              # toolchain hermetic cho T1
│  ├─ corpus/                 # 28 fixture parity T2 (gồm duplicateevent + 8 fixture P4 increment 2)
│  └─ golden/mini-{synthetic,hermetic}.json
└─ internal/
   ├─ dialect/               # descriptor OB56/1.14.0, profiles.json + ImplicitEnumValues
   ├─ compwire/              # codec wire duy nhất + fuzz/roundtrip tests
   ├─ snapshot/              # đọc/chuẩn hóa input, hash, verify drift
   ├─ generation/            # toolchain/registry/EditorGen bindings + hash helpers
   ├─ pathutil/              # path/hash tiện ích nội bộ
   ├─ syntax/                # typed AST + index model/builders (Node/Kind/TokKind/Decl/FileIndex/IndexParsedFile, D-049, V2-3a/3c-1b)
   ├─ alloc/                 # cấp ID tất định + derived table + facts/witness (V2-3b)
   ├─ blobcodec/             # framing/codec nhị phân dùng chung cho mọi disk cache (V2-3c-0)
   ├─ loader/                # builtin + EditorGen toolchain indexes (mirror/callables/editor snapshot + disk codecs, V2-3c-1c/3e-2)
   ├─ ir/                    # vocabulary IR đã bind (statement/call/operand/control..., V2-3d)
   ├─ carrier/               # descriptor registry cho carrier OB56 (pin/zero/literal/enum decode/encode, V2-3e-1)
   ├─ parser/                # hand lexer/parser (production) + antlroracle/ là recognizer ANTLR làm differential oracle (Lane 2-5)
   ├─ parallel/              # worker pool tất định không mang type compiler (D-047)
   ├─ filelock/              # OS advisory try-lock dùng chung (project lock + L3 maintenance); kernel release khi holder chết
   ├─ bind/                  # graph bind + lowering + symbol phase (GraphCtx/BoundGraph, V2-3e-3b)
   ├─ emit/                  # assembly + bundle emission (EmitCtx/Builder/GenerateBundle/Profile, V2-4b)
   ├─ incremental/           # L1 parse cache + L2 per-graph cache (V2-5); implements emit.GraphCache directly
   ├─ studiowrap/            # Studio slot adapter: argv/lock/mode/telemetry + dev CLI (RunDev); từng là module wrapper riêng
   ├─ compiler/              # pipeline: index, parse, api (cache ở incremental/, emission ở emit/)
   └─ validate/              # validator độc lập (không import compiler/emit)
```

## Nguyên tắc

- Tất định: sort trước khi hash/ghi; worker count không đổi output.
- SymbolRef trước ID; allocator là nơi duy nhất cấp ID/slot.
- Dialect là dữ liệu; không `exec` stock khi chạy production.
- Validator không dùng chung code emit.
- Cache L1/L2 chỉ chứa dữ liệu trước ID; L3 exact bundle key đầy đủ + verify.

## Parameter hóa & cache

- `backend.LoadOptions` nhận `DialectID` và `DialectProfilesPath` (file JSON cùng format `profiles.json`; fail-closed nếu sai/không khớp toolchain). Các field khác: `ProjectID/Kind/Root/AssetsDir/EditorGenDir/CompilerPath/ToolchainDir/Debug/Optimize`.
- `contract.CompileOptions` nhận `Workers` + `CacheDir` (L1 parse + L2 graph cache; không vào identity; tên cũ `ParseCacheDir` trước V2-6).
- `fccompiler` dev-mode precedence: flag > env `FC_BACKEND_{ROOT,ASSETS,EDITORGEN,COMPILER,TOOLCHAIN,OUT,WORKERS,DEBUG,OPTIMIZE,CACHE,PROOF,KIND,PROFILES,DIALECT}` > default; `-parseCache` là alias tương thích của `-cache`. ⚠️ `-kind publish` ở dev mode chỉ đưa kind vào bundle identity chứ **vẫn emit bằng backend mới** — dev CLI in cảnh báo khi dùng; artifact publish stock-direct chỉ có qua slot wrapper trong Studio phối hợp spec asar `publish-route`. Slot mode (khi argv có flag Studio) dùng `FC_WRAPPER_*`; `-workers/-cache` cũng được chấp nhận trong slot invocation và tách khỏi argv delegation.
- Cache L3: `cache.Store.Stats/Clean/Prune`; CLI `fccache stats|clean|prune -root DIR` chỉ xóa entry dưới `v2/l3/`, giữ lock files (persistent theo thiết kế: xoá lock file đang dùng sẽ tách inode giữa các process)/telemetry/L1; `Clean` đồng thời sweep staging dir/temp file mồ côi của writer bị kill khi đã cũ hơn 1 giờ. Get/Put chạy lock-free trên entry đã publish bất biến (publish nguyên tử bằng rename + recheck tại commit); lock chỉ còn ở maintenance dạng try-lock — entry bận thì skip, không bao giờ block behind compile đang chạy.
- Slot mode (`fccompiler` đặt trong slot `fccompile_external.exe`): parse argv Studio, lock theo project bằng OS advisory lock (`internal/filelock`, handle giữ suốt compile) nên kernel tự release ngay khi process chết — kill compiler không còn để lại lock sót phải chờ reclaim; route theo `FC_WRAPPER_MODE` (serve|shadow|off) + `FC_WRAPPER_ROLLBACK`/`FC_WRAPPER_ALLOWLIST`; Publish luôn stock-direct (khi nhãn `FCC_BUILD_KIND=publish/build` tới được từ spec asar `publish-route` — `crafttool install`/`verify` fail-closed khi active selection thiếu spec này); lỗi bất kỳ → fallback stock với argv gốc; flag lạ/help/version → delegate nguyên văn cho stock. Telemetry JSONL + `shadow.jsonl` nằm dưới cache root (`FC_CACHE_DIR`).
- Canonical parity: `backend.CompareOutputs(backend.ParityRequest)` (`compiler/backend/parity.go`) so stock output dir với emitter files theo tên/owner (assembly, graph, manifest rows, bindings, inventory) — không so byte vì stock ID không tất định. Dùng bởi `TestParity*` (corpus 20, PVZ project, implicit enums) và studiowrap shadow mode; `ParityReport` có `Equal()/TotalDiff()/Summary()`.
- Mutation/reject parity: `TestParityMutationsWithStock` sinh mutation grammar-agnostic (mặc định `mini`,`control`; `FC_TEST_MUTATION_FULL=1` thêm 4 corpus) và bắt stock/emitter khớp accept/reject + canonical parity; `TestRejectParityInvalidWithStock` table 3 fixture reject. Stock chấp nhận khai báo event trùng y hệt nên index gộp decl trùng cùng tên/SigHash/params (`parseCacheParserVer` v3).
- Type system chung (P4 increment 2, `D-020`..`D-023`): operand role (`EventID`/`PropID`) suy luận từ signature thư viện, profile `Roles` chỉ bổ sung API không có declaration; enum carrier suy luận từ literal member (string/Color/int, trộn = invalid); default value và `nil as T` đi qua `type_model.go` (`isKnownType`/`scalarCarrier`/`nilCastDefault`/`coercibleTo`); toàn bộ tri thức carrier (pin mirror, zero wire/literal, phân loại literal, ràng buộc int32 của enum, decode thành viên, encode literal, cờ numeric/boxed/runtime-cast) tập trung trong `carrier.go` (`CarrierRegistry` theo D-050, V2-2) — thêm carrier mới là thêm một descriptor + test parity, không sửa switch rải rác; erased generic family (`List`/`Map`) bind canonical và event type witness dùng chung `bindEventTypeWitness`. Lexer `INTERPRETED_STRING_LIT` cho phép string literal nhiều dòng.

## Kiểm tra

```powershell
go run ./tools/cmd/crafttool verify
go test ./compiler/... ./tools/...
go test ./compiler/internal/compwire -run=^$ -fuzz=FuzzCompwire -fuzztime=30s
go test ./compiler/internal/compiler -run=^$ -fuzz=FuzzLexerParser -fuzztime=30s
go test ./compiler/internal/snapshot -run=^$ -fuzz=FuzzEditorGenSymbolFingerprint -fuzztime=30s
```

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 4–5; gate R1: [`PHASE-1-COMPILER-CORE.md`](../.agents/plan/PHASE-1-COMPILER-CORE.md).
