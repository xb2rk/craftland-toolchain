# craftland-toolchain

Monorepo mới cho toolchain Craftland Studio/Free Fire UGC:

- **compiler/** — compiler FCG tất định, có incremental/parallelism/cache, thay dần compiler stock.
- **wrapper/** — adapter mỏng thay slot `fccompile_external.exe` của Studio.
- **tools/** — CLI `crafttool` cho bootstrap/verify/pin/release.
- **asar/**, **patchmod/**, **devtools/** — các unit riêng cho ASAR/loader, mod và formatter/lint/extension.
- **lab/** — oracle, differential, benchmark, thử nghiệm; không ship production.
- **.agents/** — kế hoạch, quyết định, ngữ cảnh, bằng chứng.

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
| Node | >= 24 (đã kiểm với 24.22.3)                                |
| npm  | 12.x (đã kiểm với 12.0.2)                                  |
| Git  | bất kỳ bản hiện đại                                        |

Go dùng stdlib-only; Node chỉ cần cho prettier/asar/devtools. Python không cần cho production.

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

| Lệnh                                                 | Việc                                                                              |
| ---------------------------------------------------- | --------------------------------------------------------------------------------- |
| `crafttool doctor`                                   | In version Go/Node/npm/git và kiểm file bắt buộc                                  |
| `crafttool bootstrap`                                | Kiểm toolchain + `npm ci`                                                         |
| `crafttool verify`                                   | `gofmt` + `go vet` + `go test` + prettier check (T1)                              |
| `crafttool verify --skip-format`                     | Bỏ prettier khi chỉ cần test Go                                                   |
| `crafttool bench [--project DIR] [--bench NAME]`     | Chạy benchmark Go trong `compiler` (`BenchmarkCompileProject` khi có `--project`) |
| `crafttool parity [--project DIR] [--editorgen DIR]` | Chạy corpus/project parity tests với stock                                        |
| `crafttool cache <stats\|clean\|prune> [--root DIR]` | Quản lý L3 bundle cache qua `compiler/cmd/fccache`                                |
| `crafttool version`                                  | In version repo (`VERSION`)                                                       |

`compiler/cmd/fcbackend` nhận flag `-root -assets -editorGen -compiler -toolchain -out -workers -debug -optimize -cache -proof -kind -profiles -dialect` (env `FC_BACKEND_*` tương ứng, flag thắng env, env thắng default; `-parseCache` là alias tương thích của `-cache`). `<cache>/l1` là L1/L2; cache đĩa L3 dùng `fccache`/`crafttool cache`. Wrapper vẫn là đường runtime Studio mỏng; các knob chẩn đoán nằm ở `fcbackend`/`crafttool`.

## Cấu trúc và boundary

- `compiler/` chỉ phụ thuộc stdlib + package nội bộ; `contract`/`dialect`/`compwire` là leaf.
- `wrapper/` chỉ dùng contract/API backend; không chứa thuật toán compiler/cache.
- `tools/` orchestrate bằng subprocess, không import domain compiler/ASAR.
- Go và JS/TS giao tiếp qua artifact JSON/CLI; không import chéo ngôn ngữ.
- Mỗi unit có test/version/release riêng; `release/` giữ manifest pin chéo.

## Nguyên tắc

- Tất định: mọi thứ sort trước khi hash/ghi; worker count không đổi output.
- ID/slot chỉ sinh ở allocator; cache trước ID là dữ liệu biểu tượng.
- Cache exact bundle phải key đầy đủ + verify + producer namespace; sai → fail-closed.
- Publish luôn stock direct cho tới khi package runtime gate xanh.
- Không có test/oracle = chưa xong.

## Đóng góp

Xem [`CONTRIBUTING.md`](CONTRIBUTING.md). Thay đổi lớn phải cập nhật plan/ADR trước hoặc cùng lúc.
