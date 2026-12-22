# devtools

Unit công cụ dev (Node/TS): `fc-format`/`fclint` v2, VS Code extension, tích hợp grammar/CST từ compiler.

- **Trạng thái:** chưa bắt đầu; Track B5.
- **Nguồn hiện tại:** `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format` (tự viết, không vướng bản quyền, ~90% case đã verify, 10% edge case backlog).

## Hướng

- Giữ hoạt động độc lập trong project game trước; chưa port vội vào đây.
- Khi compiler có CST/grammar ổn định: dùng chung dialect/grammar version, formatter có thể là oracle phụ cho parser.
- Mỗi thay đổi formatter/linter đi kèm corpus + test; lưu edge case tìm được thành fixture nhỏ.
- Không trở thành dependency runtime của compiler/wrapper.

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) Track B5.

## Chạy OB56 shadow từ command line

`check-ob56-shadow.ps1` chạy `fcwrap` và compiler stock trên bản sao tạm của một snapshot có hai thư mục `Assets` và `EditorGen`. Script kiểm cold, L3 HIT, thay đổi thân hàm, đổi seed EditorGen, route rollback và route Publish. Thêm `-Concurrency` để chạy hai wrapper cùng project và output, hoặc `-DebugCompile` để truyền `-d`. Log của từng bước được giữ ngay cả khi gate dừng.

`-CacheDrill` chạy riêng cold, L3 HIT, warm-edit và rollback. Chế độ này yêu cầu các lượt wrapper hoàn thành mà telemetry không có warning.

Chạy từ repo với đường dẫn snapshot, compiler và file sửa tương ứng.

```powershell
go build -o ./out/fcwrap.exe ./wrapper/cmd/fcwrap
$stock = Join-Path $env:LOCALAPPDATA 'Programs/Craftland Studio/resources/LocalData/Utilities/UGCLanguage/release/fccompile_external_OB56.exe'
./tools/tools/devtools/check-ob56-shadow.ps1 -Wrapper ./out/fcwrap.exe -Stock $stock -Snapshot 'C:/snapshots/PlantsVsZombiesFCC' -EditFile 'Scripts/Components/Client_PlantEntity.fcg' -Evidence ./evidence/ob56-pvz-shadow -DebugCompile -Concurrency
```

`drill.jsonl` ghi kết quả từng ca. `shadow.jsonl` ghi canonical diff và thời gian candidate/compare. `telemetry.jsonl` ghi route, key và exit status. `*.stderr.log` giữ profile compiler và `*.stdout.log` giữ output stock. Đây là gate CLI dùng invocation kiểu Studio. Gate Run Game còn cần route từ Studio và smoke runtime thực tế.
