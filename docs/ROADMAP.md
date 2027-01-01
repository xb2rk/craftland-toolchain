# ROADMAP — craftland-toolchain

> **Cleanup note (2026-12-31):** phase/audit records (`docs/PHASE*.md`, dated drift and
> responsibility audits) and the former `archived/` tree were removed from `main` after
> the `v1.0.0` tag and are preserved there. References below to those paths point at
> that snapshot, not at the current tree.
>
> **Condensed 2026-12-31:** the long phase-by-phase history that used to live here is
> preserved verbatim in the `v1.0.0` tag (`docs/ROADMAP.md` at that tag). This file now
> keeps only the standing rules and the currently open items; per-feature status lives
> in `compiler/FEATURE-MATRIX.json` (machine-checked), not here. Lệch thứ tự/phạm vi so
> với file này thì sửa file này kèm lý do **trước** khi code lệch.

## Vì sao big-bang lần này (bằng chứng)

- V1 hoàn thiện nhất về ngữ nghĩa nhưng `bind` trộn bind+lower+facts, thứ tự `if` là
  tri thức ngầm, parser ANTLR ~22k dòng sinh tự động.
- V2 generic theo stock thất bại vì black-box; V2.5 ba từ vựng carrier cùng tồn tại;
  V3 có hình thái tốt (typed diag, snapshot, bundle atomic, archguard) nhưng thoái hoá
  thành vá với drift đã ghi trong drift audit snapshot §12/§15.
- Quyết định: `compiler/` mới trống, mang ngữ nghĩa + bằng chứng của V1 vào hình thái
  của V3, với cơ chế chống drift bằng máy kiểm chứng (matrix bijection, archguard,
  parity harness) thay vì kỷ luật nhớ.

## Nguyên tắc bất biến

1. Một lần resolve, một lần encode: sema chốt `Ref` + `Facts`; lower chép, emit chỉ encode.
2. Một câu hỏi, một chủ sở hữu (sema/alloc/wire/dialect/validate); DAG khóa bằng archguard.
3. Matrix trước, code sau; row `ported` ⇔ fixture tồn tại và xanh.
4. Thay package = xóa đường cũ trong cùng increment. Audit kết thúc bằng test đỏ, không bằng docs thuần.
5. Parity (field-diff canonical với stock/V1 corpus) là định nghĩa của xong; số diag chỉ là điều cần.
6. Custom nội bộ tự do (table-driven, rule có ID + WHY + nguồn); giữ gofmt/vet/cổng local một lệnh.

## Cổng nghiệm thu của một increment

- Fixture đỏ theo rule ID ở boundary mới trước → implement → xoá đường cũ.
- Truth-table/probe liên quan xanh 100%; census không hồi quy so baseline đã ghi trong
  matrix row tương ứng.
- `go test ./compiler/... -count=1` + `go vet ./compiler/...` xanh; parity liên quan xanh.
- Cập nhật row FEATURE-MATRIX trong cùng commit. Regression benchmark >5% phải có lý do
  bằng văn bản trong commit message.

## Hiện tại

Trạng thái từng tính năng nằm ở `compiler/FEATURE-MATRIX.json` — file này không nhân bản
trạng thái. Tóm tắt tại thời điểm condensed: matrix complete (39 ported, 0 pending),
cổng local và CI cùng xanh.

### Còn mở (đối chiếu matrix khi làm)

| Hạng mục | Matrix row | Phạm vi còn lại |
| --- | --- | --- |
| L1 parse cache + L2 per-graph cache | `seam-cache-l1-l2` | Intentional-delta (owner chốt 2027-01-01): re-measured 2026-12-31 `BenchmarkCompile` CPU profile — parse 3.65%, sema 2.74%, validate wire-decode ~12.8%, phần còn lại chủ yếu GC; trần lợi ích L1 ~4% và L2 dạng đầu từng net-negative. Mở lại chỉ khi có trigger đo được |
| Phần còn lại của bề mặt cache cũ | `seam-cache-l3-fccache` | Intentional-delta (owner chốt 2027-01-01): L3 exact-bundle + cache CLI đã landed và là bề mặt được tiêu thụ; binary fccache/filelock/Prune-Clean không có consumer độc lập |
| Daemon/hot-reload quanh session | `seam-daemon-hotreload` | Intentional-delta (owner chốt 2027-01-01): không có long-lived client (Studio/wrapper invoke per build); mở lại chỉ khi xuất hiện daemon client |
| OB56 deltas còn lại | `ob56-deltas` | Intentional-delta cho phần chưa pin được bằng stock probe |
| Thứ tự Scripts trong manifest | `manifest-scripts-order` | Intentional-delta: union đã sort+compact thay cho spelling lặp x3 của stock |

Công việc editor/app.asar (pairing, EditorGen, UX/perf) đi theo catalog specs trong
`asar/v2/catalog/` và các audit đã freeze ở tag `v1.0.0`; không nhân bản plan ở đây.

## Memory mỗi session

Xem `AGENTS.md` mục “Memory mỗi session”: engram lưu “tại sao” theo topic của
package/row, matrix lưu trạng thái kiểm chứng được, code + fixture thắng khi xung đột.
