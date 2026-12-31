# HANDOFF — trạng thái ngày 2026-12-28 (đọc file này trước khi làm tiếp)

> Bản đầy đủ cho session mới/compaction nằm ở `CONTEXT_HANDOFF.md` (cùng thư mục)
> — gồm quy trình resume, cách chạy census/benchmark 6 project, và các bẫy đã gặp.
> File này giữ dạng ngắn để tra nhanh.

## Đã chốt hướng đi

**Audit sâu → big-bang rewrite `compiler-v3/`** với V1 làm gốc ngữ nghĩa,
V2 làm gốc tổ chức. Thiết kế: `DESIGN-BIGBANG.md`. Inventory gộp:
`INVENTORY-V1-V25.md`. Hai file này cùng `P7-AUDIT.md` + `P7-FACTS.md` là
bộ tài liệu điều khiển từ giờ; `V25-V1-V2-INVENTORY.md` (thư mục docs) là
tài liệu lịch sử, không dùng để chọn việc nữa.

## Trạng thái code (v2.5 — đóng băng làm fallback)

- Nhánh `v2.5`. Commit cuối: `9bcdaf0` (TP-E checkpoint) trên nền
  `ee326e4` TP-D, `d7ffcdc` TP-C, `9a791c1` TP-B, `0f04501` TP-A,
  `1a82fae` checkpoint trước đóng băng P7.
- `go test ./compiler-v2.5/... -count=1` + `go vet`: **xanh** tại checkpoint.
- Census oracle (`TestStockVsV25Smoke`, stock 1.14.1) lần gần nhất:
  - LethalRun: **0 diag** · plantsvspet: **0 diag** · DigAPet: **0 diag**
  - StealAPet: 74 diag (bucket chính: ident forward-field trong VarDef
    init — đã sửa sau lần census đó, chưa chạy lại) · PVZFCC: ~460 diag
    trước các fix tuple/fact-property/graphNamed cùng ngày, chưa chạy lại.
  - Lưu ý: "0 diag" **không** phải parity. Chưa có field-diff nào được chạy.
- Working tree sau checkpoint: sạch trừ `.fcsymbolcache.json` (rác, bỏ qua)
  và chính các file docs của đợt này.

## Việc còn lại nếu có ai quay lại v2.5 (không ưu tiên)

1. Chạy lại census StealAPet + PVZFCC để biết số thật sau các fix TP-E.
2. TP-F (assembly/manifest) và TP-G (parity) trên v2.5 — **đã bị thay thế**
   bởi thiết kế v3; chỉ làm nếu quyết định đổi hướng.

## Việc tiếp theo (đúng thiết kế)

1. Viết plan thực thi increment 1–2 của `DESIGN-BIGBANG.md` §9 (khung v3 +
   parity harness; frontend reuse) — theo quy trình writing-plans.
2. Trước đó: quyết định tên module/thư mục `compiler-v3/` và cách mang
   fixture của v2.5 sang (copy nguyên trạng, không sửa kỳ vọng).

## Lệnh chuẩn

```powershell
# Unit + vet (nhanh, chạy mỗi increment)
go test ./compiler-v2.5/... -count=1
go vet ./compiler-v2.5/...

# Census một project (chỉ ở cổng phase — xem DESIGN §8)
$env:FC_RELEASE_ROOT="$env:LOCALAPPDATA\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
$env:FC_PROJECT_ROOT='D:\Craftland Projects\LethalRun\Assets'
$env:FC_EDITOR_ROOT='D:\Craftland Projects\LethalRun\Temp\UGCLanguage\editorGen'
go test ./compiler-v2.5/internal/oracle -run TestStockVsV25Smoke -v -count=1 -timeout 600s

# Doctor (kiểm tra reference token hoá)
$env:CRAFTLAND_PROJECTS_ROOT='D:\Craftland Projects'
go run ./tools/cmd/crafttool doctor
```

## Kỷ luật làm việc (đừng lặp lại đợt census-driven)

- Không vá theo output của census. Bucket mới → thêm hàng vào
  `INVENTORY-V1-V25.md` kèm nguồn V1 (`file:line`) trước, mới code.
- Không resolve lại bằng tên chuỗi ngoài sema. Emit chỉ encode Ref.
- Mọi thay đổi hành vi: test đỏ trước, trong cùng increment xoá đường cũ.
- Không chạy đủ 6 project trừ cổng phase; LethalRun là gauge nhanh.
- Mọi xác nhận phải có lệnh chạy thật + output.

## Tài liệu theo thứ tự đọc

1. `DESIGN-BIGBANG.md` — quyết định và kiến trúc đích.
2. `INVENTORY-V1-V25.md` — audit gộp V1/v2.5 và trạng thái nợ.
3. `P7-FACTS.md` — hợp đồng facts (nguồn của Ref union).
4. `P7-AUDIT.md` — shape từng category kèm `file:line` của V1.
5. `P7-BASELINE.md` — số census gốc để đối chiếu khi cần.
