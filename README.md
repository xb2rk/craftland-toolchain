# craftland-toolchain

Deterministic FCG compiler replacement for Craftland Studio (OB56), plus the
ASAR patching toolchain and stock parity oracle around it. Go, stdlib-only core.

## Trạng thái hiện tại

- **`compiler/` là code đang phát triển duy nhất** — compiler mới (`craftland/compiler`),
  kết quả đợt big-bang `refactor/v1` (đã merge vào `main`). Mọi thay đổi mới land ở đây.
- **`archived/` đóng băng** (`compiler-v1`, `compiler-v2`, `compiler-v2.5`, `compiler-v3`,
  agents/docs cũ): oracle ngữ nghĩa và bằng chứng, **không sửa** — chỉ đọc để trích facts.
- **`lab/`** giữ tài sản bằng chứng parity/oracle (`lab/oracle`, `lab/stock-oracle`,
  `lab/grammar-oracle`); không ship production.
- **`asar/`** — unit ASAR/loader/runtime của Studio; **`tools/`** — CLI `crafttool`
  bootstrap/verify/pin/release.

## Đọc trước khi làm

1. [`AGENTS.md`](AGENTS.md) — luật làm việc của repo (nguồn sự thật khi bắt đầu session).
2. [`docs/ROADMAP.md`](docs/ROADMAP.md) — phase hiện tại và cổng nghiệm thu.
3. [`compiler/FEATURE-MATRIX.json`](compiler/FEATURE-MATRIX.json) — trạng thái từng tính năng.
4. [`CONTRIBUTING.md`](CONTRIBUTING.md) — quy trình đóng góp.

## Yêu cầu môi trường

| Tool | Version |
| ---- | ------- |
| Go   | Theo `compiler/go.mod` và `tools/go.mod` (hiện tại 1.27.5), dùng `go.work` ở root |
| Node | >= 24 (chỉ cần cho prettier/asar) |
| Git  | Bản mới |

Go dùng stdlib-only; Node chỉ cần cho prettier/asar.

Lưu ý stock ASAR: bản `app.asar` của Studio **nằm ngoài Git** (không commit vào repo).
`crafttool verify` tìm stock qua biến môi trường `CRAFTLAND_STOCK_ASAR` hoặc bản cài
Studio local; sha256 pin tại [`tools/stock-hashes.json`](tools/stock-hashes.json).
Không có stock thì asar-v2 stock gate được skip rõ ràng, các cổng Go vẫn chạy.

## Bắt đầu

```powershell
git clone <repo-url> craftland-toolchain
cd craftland-toolchain
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
```

Hoặc build `crafttool` một lần:

```powershell
go build -o out/crafttool.exe ./tools/cmd/crafttool
./out/crafttool.exe bootstrap
./out/crafttool.exe verify
```

Cài hook chặn AI co-author trailer (khuyến nghị, xem `AGENTS.md`):

```bash
git config core.hooksPath scripts/hooks
```

## Lệnh thường dùng

| Lệnh                                                 | Việc                                                                                                                               |
| ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `crafttool doctor`                                   | In version Go/Node/npm/git và kiểm tra các reference máy thật                                                                      |
| `crafttool bootstrap`                                | Kiểm toolchain + `npm ci`                                                                                                          |
| `crafttool verify`                                   | publish-label + asar-v2 catalog validate + `gofmt` (warn) + `go vet` + `go test` + prettier                                        |
| `crafttool verify --skip-format`                     | Bỏ prettier khi chỉ cần test Go                                                                                                    |
| `crafttool bench [--project DIR] [--bench NAME]`     | Chạy benchmark Go trong `compiler` (`BenchmarkCompileProject` khi có `--project`)                                                  |
| `crafttool parity [--project DIR] [--editorgen DIR]` | Chạy corpus/project parity tests với stock                                                                                         |
| `crafttool cache <stats\|clean\|prune> [--root DIR]` | Quản lý L3 bundle cache qua `fccompile cache` (delegate)                                                                                 |
| `crafttool version`                                  | In version repo (`VERSION`)                                                                                                        |

Cổng tối thiểu trước khi báo xong một increment (xem `AGENTS.md` mục Luật test):

```bash
go test ./compiler/... -count=1
go vet ./compiler/...
```

`compiler/cmd/fccompile` là binary hợp nhất: dev CLI (compile + `cache` admin) và slot
binary cho Studio (tự nhận diện argv stock `-i/-o/-e/-s/-g/-bnd`, routing theo kind/mode
trong `compiler/internal/studiowrap`; gọi tay bằng subcommand `wrap`).

## Cấu trúc và boundary

- `compiler/` chỉ phụ thuộc stdlib + package nội bộ; `contract`/`dialect`/`wire` là leaf.
  Luồng dữ liệu: `Snapshot → AST → sema (Ref + Facts) → alloc freeze → IR → wire .fcg/.fccb → validate`.
- Slot adapter Studio nằm trong `compiler/internal/studiowrap` và dùng contract/API backend.
- `tools/` orchestrate bằng subprocess, không import domain compiler/ASAR.
- Go và JS/TS giao tiếp qua artifact JSON/CLI; không import chéo ngôn ngữ.
- Mỗi unit có test/version riêng; dùng `CHANGELOG.md` + git history cho release notes.

## Nguyên tắc

- Tất định: mọi thứ sort trước khi hash/ghi; worker count không đổi output.
- ID/slot chỉ sinh ở allocator; cache trước ID là dữ liệu biểu tượng.
- Cache exact bundle phải key đầy đủ + verify + producer namespace; sai ⇒ fail-closed.
- Publish luôn stock-direct cho tới khi package runtime gate xanh (route phụ thuộc nhãn
  `FCC_BUILD_KIND` do spec `publish-route` gắn trong app.asar đã patch); thiếu nhãn thì
  wrapper không phân biệt được Publish với Preview và sẽ dùng emitter mới — `crafttool
  install`/`verify` fail-closed khi selection thiếu spec này.
- Không có test/oracle = chưa xong. Parity với stock (field-diff canonical) là định nghĩa
  của "xong" cho hạng mục ngữ nghĩa.

## Đóng góp

Xem [`CONTRIBUTING.md`](CONTRIBUTING.md). Commit chỉ mang author là người dùng — cấm
trailer `Co-authored-by` của AI. Thay đổi lớn phải cập nhật `AGENTS.md`/`docs/ROADMAP.md`
trước hoặc cùng lúc.
