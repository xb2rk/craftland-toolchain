# AGENTS.md — craftland-toolchain

Luật làm việc cho mọi agent/worker trong repo này. File này thắng mọi thói quen mặc định của model. Khi xung đột với cách làm "nhanh nhất để test xanh", luật dưới đây thắng.

## Ưu tiên số một: đập đi xây lại, không vá

- **Cấm vá chồng lên representation sai.** Khi chạm vào một package mà representation của nó sai (CST hình ANTLR trong binder, diagnostics dạng chuỗi, nhiều disk-format tự chế, tri thức stock nằm trong Go code), thay cả package trong một increment — không sửa từng hàm.
- Mỗi increment rewrite = **thay thế + xoá đường cũ trong cùng thay đổi**. Không để hai implementation song song sống quá một increment. "Tạm thời" không có hạn là nợ bị cấm.
- Đơn vị công việc chuẩn: *"thay package X, xoá Y/Z, gate là parity corpus + benchmark"*. Không dùng đơn vị *"sửa hàm A"* cho code thuộc diện rewrite.
- Chỉ giữ lại đúng hai thứ khi rewrite: (1) external contracts (argv slot Studio, output bundle/manifest canonical-parity với stock, tính deterministic) và (2) bằng chứng hành vi đã pin (corpus/golden/probe/test). Mọi thứ khác — tên package, API nội bộ, đường chuyển tiếp — được phá tự do.
- Thứ tự ưu tiên khi xét một thay đổi: **bảo trì > đúng đắn có bằng chứng > dễ mở rộng > tối ưu có đo lường > tốc độ viết code**. Tối ưu không đo bằng benchmark thì không tính là tối ưu.

## Bản đồ monorepo & ranh giới (đọc trước khi đụng bất kỳ unit nào)

| Unit | Vai trò | Ranh giới cứng |
|---|---|---|
| `compiler/` | Lõi compiler FCG tất định (Go stdlib-only) + binary `fccompiler` gộp slot/dev + `fccache` | Chỉ import stdlib + package nội bộ `craftland/compiler/...`; không biết JS; không spawn stock lúc runtime (trừ slot fallback có chủ đích) |
| `asar/` | Patch `app.asar` của Studio: spec catalog (product/loader/trials/retired), loader runtime, CLI build/verify | Không import Go/compiler; stock `app.asar` chỉ đọc+patch, không bao giờ ghi đè ngoài quy trình release có gate |
| `tools/` | `crafttool`: bootstrap/verify/parity/bench/cache/install/release orchestration bằng subprocess | Không import domain compiler/ASAR; đi qua CLI/artifact JSON |
| `lab/` | Thí nghiệm, oracle, benchmark ngoài production (VD `lab/antlr-oracle`, `lab/wasm`) | Không được production binary import; khi một thứ tốt nghiệp vào production thì chuyển nhà tử tế, không tham chiếu ngược |
| `docs/`, `.agents/` | Tài liệu kiến trúc/quyết định (`.agents/memory/DECISIONS.md`, evidence) và lịch sử plan; `docs/compiler-audit-a0.md` là báo cáo audit nền | Lịch sử để ở đây/git log, không nhét vào comment code |

- Giao tiếp liên ngôn ngữ duy nhất: artifact JSON/CLI ở `tools/`, và **env contract** `FCC_*` giữa `asar` ↔ slot wrapper (chi tiết ở R7 + `asar/docs/COMPILER-ENV-CONTRACT.md` khi hoàn thành). Không đường tắt nào khác.
- Nguồn sự thật cho đường dẫn máy thật: Studio ở `%LOCALAPPDATA%\Programs\Craftland Studio\...`, project thật ở `%USERPROFILE%\Documents\Craftland Studio\Projects\`. Kiểm tra bằng mắt/hash trước khi khẳng định thiếu môi trường.
- Lệnh chuẩn: `go run ./tools/cmd/crafttool verify` (gate tổng: Go test/vet + asar specs + prettier), `go test ./compiler/...`, `npm --prefix asar run check`. Đọc README của từng unit trước khi sửa unit đó.

### Luật riêng cho `asar/`

- Spec là unit thay thế có anchor được pin: sửa spec phải kèm test catalog; `active.json` là nguồn chọn tập production — thiếu `publish-route` trong selection là lỗi fail-closed ở cả `specs load` lẫn `crafttool install/verify`, không bao giờ tự ý gỡ.
- Mọi thay đổi spec chạm Publish/Build routing phải chứng minh được bằng test: publish/build → stock-direct khi có nhãn `FCC_BUILD_KIND`.
- Build/test mặc định dùng **bản copy stock ngoài Git** (`evidence/` hoặc env `FC_TRACK_B_STOCK`); tuyệt đối không trỏ test hay build output vào live Studio nếu chưa có duyệt riêng cho phiên trial đó.
- Runtime modules trong `asar/runtime/` chạy *bên trong* Studio: mọi snippet/module phải fail-open về phía stock (lỗi hook không được làm hỏng Studio), và tôn trọng bypass publish/build/`-c` như luật hiện có.

### Luật riêng cho `tools/`

- `crafttool` là orchestrator: gọi subprocess và kiểm artifact, không chứa logic domain compiler/ASAR. Logic mới thuộc về unit sở hữu domain đó; `tools/` chỉ wiring + gate.
- Verify/install fail-closed: thiếu file bắt buộc, thiếu spec guard, hash artifact lệch → lỗi rõ ràng, không "cố chạy tiếp".

## Đợt Compiler V2 (branch `feat/compiler-v2`) — trạng thái & luật riêng

- **V1 (`compiler/`) đóng băng** kể từ đợt này: không tính năng mới, không refactor thêm; chỉ bugfix chặn đường nếu thật sự cần cho slot đang chạy. Mọi phát triển compiler diễn ra trong **`compiler2/`** (module `craftland/compiler2`).
- Plan hiện hành của đợt V2 nằm ở `.agents/plan/COMPILER-V2-REWRITE-PLAN.md` — đọc nó trước khi làm bất kỳ task compiler nào. Các plan V2 cũ (`PHASE-4-COMPILER-V2-*`, `ROADMAP-COMPILER-V2.md`) là đợt trước, chỉ còn giá trị lịch sử/bằng chứng.
- **Không compatibility shim/facade**: repo chỉ có một người dùng/phát triển/test. Thứ duy nhất phải giữ tương thích là định dạng Studio nhìn thấy (wire + `ScriptManifest.json` chuẩn stock) và env contract với `asar/`. JSON nội bộ, identity, cache format được thiết kế lại tự do.
- Cấu trúc code bắt buộc trong `compiler2/`: một struct `config.Config` bất biến sau `Validate()`; **env chỉ được đọc ở adapter** (`cmd/`, `studiowrap/`), lõi cấm `os.Getenv`; một object `Generation` duy nhất mang descriptor/opcode/carriers/toolchain snapshot xuyên pipeline — cấm nhồi thêm field rời vào nhiều struct; interface ít, đặt ở phía tiêu thụ (seam thật: blob store + biên filesystem đầu vào).
- Goroutine/song song hoá **được phép và khuyến khích khi có đo lường**: chỉ ở driver theo file/stage độc lập, worker có chặn, merge canonical để output không phụ thuộc worker count, kèm test determinism + race ở gate. Tối ưu không có số trước/sau không tính.
- Quyết định kiến trúc mới thuộc đợt V2 ghi vào `.agents/memory/DECISIONS.md` theo format D-xxx hiện có (append, không sửa quyết định cũ).

## Kiến trúc đích (bất biến, không tự ý đổi)

Sơ đồ đầy đủ và lý do nằm trong plan hiện hành (`.agents/plan/COMPILER-V2-REWRITE-PLAN.md`). Tóm tắt bất biến:

- Lõi là pipeline thuần theo phase: `source → lexer/parser → AST → resolve → bind → IR → alloc(freeze) → emit → validate`. Không phase nào tự đọc đĩa trừ `source`/`toolchain` ở đầu vào; không phase nào quay lại phase trước.
- Tri thức của một đời compiler là **data đã pin hash** trong dialect descriptor (profile, opcode, carrier pins, wire schema, roles, features). Go code chứa thuật toán + encoder theo tên khái niệm. Thêm đời compiler = thêm data + fixtures, sửa 0 dòng thuật toán.
- Parser thuần (source → AST, không IO/cache/thread). Cache là storage theo content-hash nằm *dưới* parser, trong suốt với lõi. Parallelism chỉ ở driver, per-file; core logic không biết tới worker.
- `backend` public API chỉ có Session (`LoadSession/Compile`). Parity/comparator là công cụ test/lab, không ship.
- Binary production không chứa ANTLR. Oracle ANTLR sống ở `lab/antlr-oracle`, có điều kiện hết hạn.
- Publish/Build luôn stock-direct. Mọi lỗi ở slot wrapper → fallback stock với argv gốc (fail-closed).

## Test là một phần của sản phẩm, không phải việc phụ

- Mọi package có test in-package cạnh code; helper dùng chung chỉ ở `compiler/internal/testenv` (không tạo `shared/`/`util/`).
- Tên test phát biểu hành vi/intent. Đường dẫn fixture luôn qua `testenv` (`RepoRoot/CorpusRoot/FixtureRoot`), cấm relative path giòn (`../../testdata`).
- Test cần stock thật: máy này có sẵn Studio + `fccompile_external.real.exe` khớp pin — dùng nó làm gate thật, đừng viện lý do "không có môi trường". Thiếu stock/editorGen thì skip có lý do rõ ràng.
- Parity (corpus + mutation full + golden) và benchmark (hermetic + pinned + project thật qua `FC_TEST_PROJECT`) là gate của mọi increment rewrite. Regression >5% phải có lý do ghi trong commit.
- Thêm test khi cần là khuyến khích mạnh: phủ quyết định thiết kế (vì sao chọn cách này) bằng test tên-hành-vi sẽ rẻ hơn gỡ rối sau này.

## Comment & tính đọc được (code chủ yếu do LLM viết/sửa)

- Comment viết *tại sao* và *invariant*, không mô tả lại *cái gì*. Package doc + doc comment cho exported symbol là bắt buộc ở code mới/sửa lớn.
- Cấm comment khảo cổ: không "Port of the legacy…", "former fcwrap", "V2-3e-3b", "until Lane 5…". Lịch sử nằm ở git log/ADR. Cấm tiền tố lỗi cũ (`fcwrap:`).
- Hàm dài: chia phase bằng blank line và tách hàm có tên theo phase; tên hàm tốt là mục lục. Banner `// ---` chỉ cho bảng dữ liệu lớn.
- File production quá ~600 dòng là dấu hiệu phải tách theo trách nhiệm khi chạm vào.

## Kỷ luật thực thi

- Plan hiện hành là nguồn sự thật về thứ tự và gate. Làm đúng thứ tự; nếu thực tế buộc lệch, sửa plan trước (ghi lý do), không lệch lặng lẽ.
- Mỗi increment: test đỏ trước → implement thay thế → xoá đường cũ → parity + benchmark gate → một commit revert độc lập được. Số đo perf ghi vào commit.
- Không "để dành xoá sau": đường cũ còn tồn tại sau khi gate xanh là chưa xong task.
- Trước khi tuyên bố xong: chạy toàn bộ suite liên quan (không chỉ file vừa sửa), `go vet`, grep các dấu hiệu nợ đã cấm (dual-path, `map[string]bool` diagnostics, opcode const trùng, `os.ReadFile` trong core stages).
