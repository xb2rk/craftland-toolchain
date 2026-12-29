# craftland-toolchain

Monorepo cho toolchain Craftland Studio / Free Fire UGC.

- **compiler/** - compiler FCG deterministic, có incremental/parallelism/cache; thay thế compiler stock.
- **tools/** - CLI `crafttool` cho bootstrap/verify/pin/release; có `tools/devtools/` cho script hỗ trợ.
- **asar/** - unit ASAR/loader/runtime/specs.
- **lab/** - oracle, differential, benchmark, thử nghiệm; không ship production.
- **.agents/** - kế hoạch, quyết định, ngữ cảnh, bằng chứng.

Repo `craftland-patcher` cũ đã **đóng băng** làm oracle/tham chiếu; xem [`.agents/archived/OLD-REPO.md`](.agents/archived/OLD-REPO.md).

## Đọc trước khi làm

1. [`.agents/plan/MASTER-PLAN.md`](.agents/plan/MASTER-PLAN.md)
2. [`.agents/plan/TEST-PLAN.md`](.agents/plan/TEST-PLAN.md)
3. [`.agents/plan/TRACEABILITY.md`](.agents/plan/TRACEABILITY.md)
4. [`.agents/memory/DECISIONS.md`](.agents/memory/DECISIONS.md)

## Yêu cầu môi trường

| Tool | Version                                                    |
| ---- | ---------------------------------------------------------- |
| Go   | 1.27.5 (theo `compiler/go.mod`, `tools/go.mod`, `go.work`) |
| Node | >= 24                                                      |
| npm  | 12.x                                                       |
| Git  | bản mới                                                    |

Go dùng stdlib-only; Node chỉ cần cho prettier/asar.

## Bắt đầu

```powershell
git clone <repo-url> craftland-toolchain
cd craftland-toolchain
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
```

Hoặc build `crafttool` một lần:

```powershell
go build -o out/crafttool.exe ./tools/cmd/crafttool
./out/crafttool.exe bootstrap
./out/crafttool.exe verify
```

## Lệnh thường dùng

| Lệnh                                                 | Việc                                                                                                                               |
| ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `crafttool doctor`                                   | In version Go/Node/npm/git và kiểm file bắt buộc                                                                                   |
| `crafttool bootstrap`                                | Kiểm toolchain + `npm ci`                                                                                                          |
| `crafttool verify`                                   | publish-label + asar-v2 catalog validate (cần `npm --prefix asar/v2 run build`) + `gofmt` (warn) + `go vet` + `go test` + prettier |
| `crafttool verify --skip-format`                     | Bỏ prettier khi chỉ cần test Go                                                                                                    |
| `crafttool bench [--project DIR] [--bench NAME]`     | Chạy benchmark Go trong `compiler` (`BenchmarkCompileProject` khi có `--project`)                                                  |
| `crafttool parity [--project DIR] [--editorgen DIR]` | Chạy corpus/project parity tests với stock                                                                                         |
| `crafttool cache <stats\|clean\|prune> [--root DIR]` | Quản lý L3 bundle cache qua `fccompile cache` (delegate)                                                                                 |
| `crafttool version`                                  | In version repo (`VERSION`)                                                                                                        |

`compiler/cmd/fccompile` là binary hợp nhất: dev CLI (compile + `cache` admin) và slot binary cho Studio (tự nhận diện argv stock `-i/-o/-e/-s/-g/-bnd`, routing theo kind/mode trong `compiler/internal/studiowrap`; gọi tay bằng subcommand `wrap`). Cache đĩa L3 dùng `fccompile cache`/`crafttool cache`.

## Cấu trúc và boundary

- `compiler/` chỉ phụ thuộc stdlib + package nội bộ; `contract`/`dialect`/`compwire` là leaf.
- Slot adapter Studio nằm trong `compiler/internal/studiowrap` và dùng contract/API backend.
- `tools/` orchestrate bằng subprocess, không import domain compiler/ASAR.
- Go và JS/TS giao tiếp qua artifact JSON/CLI; không import chéo ngôn ngữ.
- Mỗi unit có test/version riêng; dùng `CHANGELOG.md` + git history cho release notes.

## Nguyên tắc

- Tất định: mọi thứ sort trước khi hash/ghi; worker count không đổi output.
- ID/slot chỉ sinh ở allocator; cache trước ID là dữ liệu biểu tượng.
- Cache exact bundle phải key đầy đủ + verify + producer namespace; sai => fail-closed.
- Publish luôn stock direct cho tới khi package runtime gate xanh. Việc route này phụ thuộc nhãn `FCC_BUILD_KIND=publish/build` do spec `publish-route` gắn trong app.asar đã patch (thread `fcMode` và forward vào env spawn); selection mặc định (`asar/v2/catalog/catalog.json`, field `selection`) chứa spec này, `crafttool install`/`verify` fail-closed khi selection thiếu — không có nhãn thì wrapper không phân biệt được Publish với Preview và sẽ dùng emitter mới.
- Không có test/oracle = chưa xong.

## Đóng góp

Xem [`CONTRIBUTING.md`](CONTRIBUTING.md). Thay đổi lớn phải cập nhật plan/ADR trước hoặc cùng lúc.
