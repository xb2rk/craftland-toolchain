# P7 Baseline — 6 project (2026-12-28)

Baseline trước khi làm P7-A→D, chạy bằng oracle harness hiện tại
(`TestStockVsV25Smoke`, env `FC_RELEASE_ROOT` = installed stock **1.14.1**
`DAC143C3…0261E`, `FC_PROJECT_ROOT=<proj>/Assets`,
`FC_EDITOR_ROOT=<proj>/Temp/UGCLanguage/editorGen`).

Điều kiện tiên quyết đã sửa trong cùng đợt: panic nil-submessage trong
`wire.EncodeMsg` (event rule unsupported trả nil → crash toàn bộ compile
trên LethalRun) được khóa ở 3 lớp (`EncodeMsg` nil-safe, `MsgsToAny` bỏ nil,
`validate` quét nil lồng). Số liệu dưới đây là **sau** fix đó; trước fix,
LethalRun không có census (panic).

## Kết quả tổng

| Project | `.fcg` | Stock exit | v2.5 diags | emit.unsupported | sema diags | Graphs/blobs |
|---|---:|---|---:|---:|---:|---:|
| LethalRun | 115 | 0 | 9.394 | 9.390 | 4 `type_mismatch` | 115/115 |
| plantsvspet | 117 | 0 | 10.172 | 10.172 | 0 | 117/117 |
| DigAPet | 256 | 0 | 31.622 | 31.620 | 2 `bad_operand` | 256/256 |
| StealAPet-2611041441-build | 295 | 0 | 27.689 | 27.688 | 1 `type_mismatch` | 295/295 |
| PlantsVsZombiesFCC | 320 | 0 | 32.246 | 32.246 | 0 | 320/320 |
| fish-it | 502 | **1** | 34.775 | 34.775 | 0 | 502/502 |
| **Tổng** | **1.605** | | **145.898** | **145.891** | **7** | |

Ghi chú:

- **fish-it stock exit 1 là lỗi có sẵn trong project**, không phải v2.5:
  `[Error_PropInitNotConst] ... ROLL_POP_SCALE Vector2` (stock 1.14.1 tự
  reject 1 construct). Parity cho fish-it phải tính thêm điểm này.
- Sema sạch gần như tuyệt đối trên cả 6 project (7 diag / 1.605 file):
  backlog P7 nằm ở **emit**, không ở parser/sema.
- "0 diag" của các project khác ở lần chạy trước (PVZ/fish-it) chỉ là
  trước khi oracle chạy qua `session.Compile` đầy đủ; census này là số thật.

## Backlog theo category (tổng 6 project, top-15 từng project cộng lại)

| # | Category (diag message) | Tổng xấp xỉ | Hạng mục P7 |
|---|---|---:|---|
| 1 | `unsupported emit expr call` | ~37.158 | P7-B calls |
| 2 | `unsupported emit expr member` | ~15.571 | P7-B member read |
| 3 | `unsupported assign target member` | ~11.835 | P7-B member write |
| 4 | `unsupported emit expr cast` | ~7.700 | P7-B/C cast |
| 5 | `unsupported emit expr index` | ~7.048 | P7-B index read |
| 6 | `unsupported emit expr list` | ~4.099 | P7-C list literal |
| 7 | `unsupported assign target index` | ~4.113 | P7-B index write |
| 8 | `unsupported emit expr map` | ~3.440+ | P7-C map literal |
| 9 | `unsupported emit for-range` | ~2.738 | P7-B for-range |
| 10 | `unsupported emit numeric-for` | ~1.984+ | P7-B numeric for |
| 11 | `unsupported emit expr vector` | ~1.563+ | P7-C vector |
| 12 | `unsupported emit expr locstring` | ~1.287+ | P7-C LocString |
| 13 | `unsupported emit stmt compound_assign` | ~701+ | P7-B compound |
| 14 | `unsupported emit stmt incdec` | ~319+ (PVZ) | P7-B incdec |
| 15 | `unsupported emit call <Name>` (WaitForMillisecond, Append, Remove, DispatchEventToEntity, LogInfo, Ensure, Check, Destroy…) | ~2.000+ | P7-B builtin/stmt calls |
| 16 | `unsupported emit event rule <Name>` | có ở mọi project | P7-A/B event IDs |

Số "+" = chỉ mới cộng các project mà category lọt top-15; tổng thật cao hơn.

## Thứ tự thực thi (đã chốt)

0. Reference/docs token hoá + `doctor` xanh (xong cùng đợt baseline).
1. **P7-A Foundation**: `NameSpan` AST→IR cho field/param/func/member/loop vars;
   emit dùng pos thật (bỏ `:0:0`, bỏ `col+i`); `f9` unresolved → diag;
   `graphDeclareValue` theo `[platform_client]`; local slot order chuẩn.
2. **P7-B Core**: calls (local/graph/builtin/indirect/start/wait), member/index
   read+write, cast, compound/incdec, for/for-range, operators return type.
3. **P7-C Advanced values**: list/map/tuple/vector/LocString/typeof/funcpoint/
   outvar/generic-postfix, enum/resource operands.
4. **P7-D Assembly/manifest/validate/parity**: assembly `.fccb` messages,
   manifest rows, validate invariants mạnh, field-diff harness
   (stock decode ↔ v2.5 `wire.Msg`) + census lại cả 6 project.

Mỗi bước: test đỏ/expected → implement → xoá đường fake → chạy
`go test ./compiler-v2.5/... -count=1` + `go vet` → census LethalRun
(gauge nhanh) → ghi số mới vào file này.
