# Perf Baseline — Core Rewrite (R0, 2026-12-23)

Máy đo: AMD Ryzen 7 8745H, Windows. Mọi task R1–R7 so số của mình với file này;
regression >5% không có lý do ghi trong commit là chặn merge. Cập nhật file này
chỉ kèm lý do thay đổi baseline (đổi máy/đổi phương pháp).

## Hermetic / pinned (benchtime=20x)

| Benchmark | Thời gian | Alloc |
|---|---|---|
| `BenchmarkCompileHermeticMini` | ~4.8 ms/op | ~573 KB, ~5.6k allocs |
| `BenchmarkSnapshotLoadHermetic` | ~1.74 ms/op | ~71 KB, ~340 allocs |
| `BenchmarkIndexHermeticMiniNoCache` | ~0.67 ms/op | ~114 KB |
| `BenchmarkIndexHermeticMiniParseCacheWarm` | ~0.98 ms/op | ~84 KB (warm chậm hơn parse lại ở file nhỏ) |
| `BenchmarkCompilePinnedToolchainMini` (đường cũ `Backend.Compile`) | ~31 ms/op | ~5.5 MB, ~19.4k allocs |
| `BenchmarkLoadBuiltinIndexPinnedCold` | ~84 ms/op | **~62 MB, ~456k allocs** |

## Compiler V2 (branch `feat/compiler-v2`)

| Đo | Thời gian | Alloc | Ghi chú |
|---|---|---|---|
| `BenchmarkLoadSyntheticToolchain` (compiler2) | ~1.03 ms/op | ~270 KB, ~530 allocs | Harvest tổng hợp hoàn chỉnh (exe+libs+mirror+editor) |
| `BenchmarkLoadPinnedToolchainCold` (compiler2, fish-it EditorGen, stock thật) | ~38.7 ms/op | ~12.2 MB, ~77k allocs | So baseline v1 `BenchmarkLoadBuiltinIndexPinnedCold` 84ms/62MB/456k allocs: **giảm ~54% thời gian, ~80% allocs** — đạt gate V1 (≥50%). V2 harvest còn thêm parse EditorGen mà baseline v1 không tính. |
| `BenchmarkBindSynthetic` (compiler2) | ~0.046 ms/op | ~33 KB, ~313 allocs | Bind hermetic nhỏ |
| `BenchmarkBindRealProject` fish-it (compiler2, gồm rebuild registry mỗi vòng; library/EditorGen AST đã cache trong Generation) | ~345 ms/op | ~522 MB/op, ~1.60M allocs/op | Bind 502 graphs. So với mốc 448ms/846MB trước cache: giảm ~23% thời gian, ~38% allocs nhờ AST cache + resolve memoization. Thời điểm đo giữa chừng từng phình 9.1s/op do fallback scan tuyến tính; đã sửa bằng cache dựng một lần (project decl by name, editor enum/event maps, carrier cache). Smoke: fish-it **0 diagnostics**; PVZ (sau khi EditorGen được regen bằng Studio) cũng **0 diagnostics** trên 315 graphs. |
| Libraries hash | — | — | V2 dùng canonical encoding (path+digest+size) thay JSON-map của v1; pin trong `compiler2/internal/dialect/data/profiles.json` đã cập nhật theo định nghĩa mới (`7f8bfa1b…2849d`). Compiler/mirror/meta pins giữ nguyên giá trị sha256 của file. |

| `BenchmarkParseRealProject` fish-it (502 file, Manager preload, gồm chi phí `string(bytes)` của harness) | ~227 ms/op | ~215 MB/op, ~783k allocs/op | Frontend V2 (lexer+parser→AST) |
| `BenchmarkParseRealProject` PVZ (315 file) | ~206 ms/op | ~204 MB/op, ~697k allocs/op | Frontend V2 |

Ghi chú V2 frontend: parse sạch 0 diagnostics trên corpus 28 fixture, toàn bộ
48 toolchain `.fcc` thật, và assets của 11 project thật (fish-it, Bee-Swarm,
DigAPet, stealapet, PlantsVsZombiesFCC, MazeTerror, LethalRun, plantsvspet,
pvc, souldungeon, SpeedyRace). Differential decl-inventory so v1 index: khớp
48/48 toolchain và 525/525 fish-it; corpus chỉ còn khác biệt có chủ đích
(qualified event name giữ nguyên, duplicate event giữ ở tầng AST) — xem
`internal/parser/golden_test.go` (AST golden 61 file) để khoá hồi quy cấu trúc.
Số allocs/op cao chủ yếu do AST nodes cho hàng trăm file — tối ưu sau bằng
interning/pooling khi bind/emit tiêu thụ AST (đo lại ở V3/V4). Type-arg
pre-scan (token-level, chặn speculative parse trên phép so sánh) đo được
~0% trên corpus này (231ms vs 227ms, trong biên nhiễu) — giữ vì chặn đường
lãng phí trên code nhiều phép so sánh, không tuyên bố tăng tốc.

| `BenchmarkEncodeDecodeGraph` (compiler2 compwire) | ~0.006 ms/op | ~4.2 KB, 63 allocs | Encode+decode một Graph mẫu (rules/functions/params lồng nhau) |
| `BenchmarkAssemblyEncode` (compiler2 emit) | ~0.017 ms/op | ~9.0 KB, 234 allocs | Encode một Assembly header mẫu (5 types/4 props/2 comps/enum/event) |
| `BenchmarkGraphEncode` (compiler2 emit) | ~0.021 ms/op | ~13.4 KB, 242 allocs | Encode một Graph mẫu đã dựng (fields + func + statements) |

## Project thật (stock `.real.exe` khớp pin `3349e38d…108c`)

Đo bằng `BenchmarkCompileProject` (`-benchtime=3x`, in-process, lặp `Backend.Compile`
đường cũ với `CacheDir` dùng chung nên các vòng sau ấm L1/L2) và bằng binary dev
`fccompiler` (`-workers 4`, đường Session) chạy process thật:

| Project | Files `.fcg` | Bench in-process | Dev binary lạnh (cache mới) | Dev binary ấm L1/L2 |
|---|---|---|---|---|
| fish-it | 502 | 3.68 s/op (~2.93 GB allocs/op, ~24.2M allocs/op) | 7.38 s | 3.68 s |
| PlantsVsZombiesFCC (PVZ) | 315 | **FAIL: 29 diagnostics `local-value`** | — | — |

Ghi chú:

- PVZ hiện không compile sạch trên EditorGen snapshot đang có trên đĩa (29 lỗi
  `local-value`). Đây là parity gap có sẵn trước Core Rewrite; đích xử lý là R4
  (bind viết lại). Không dùng PVZ làm project đo cho tới khi nó xanh trở lại —
  khi đó bổ sung số PVZ vào bảng này trong cùng commit làm nó xanh.
- Các project còn lại (Bee-Swarm, DigAPet, LethalRun, MazeTerror, stealapet…)
  hiện thiếu `Temp/UGCLanguage/editorGen` trên đĩa (Studio sinh khi mở project),
  nên chưa đo được bằng `BenchmarkCompileProject` cho tới khi được mở qua Studio
  (bản copy) một lần.
- Chênh lạnh/ấm ở fish-it ~3.7s là phần harvest toolchain + parse/index + ghi
  cache lần đầu — đúng chi phí các task R2/R3/R6 nhắm tới.
