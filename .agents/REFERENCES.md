# References — pointer tới registry máy thật

**Nguồn duy nhất:** [`docs/REFERENCE-INDEX.json`](../docs/REFERENCE-INDEX.json) (máy-đọc,
được `crafttool doctor` expand và kiểm tra hash). File này **không** nhân bản bảng id/path/hash —
bản cũ từng lệch với JSON (đường dẫn ext đã biến mất, GRAMMAR SoT cũ, lệnh test của đời trước)
nên đã bị thu thành pointer ở đợt dọn SoT 2026-12-29. Sửa registry thì sửa JSON trong cùng
commit; khi path/hash lệch: báo drift, cập nhật JSON kèm bằng chứng, chạy đối chứng parity
trước khi re-pin stock compiler.

## Token chuẩn hoá (tóm tắt; bản đầy đủ nằm trong JSON `policy`)

| Token | Nguồn expand | Ghi chú |
| --- | --- | --- |
| `${LOCALAPPDATA}` | `os.UserCacheDir()` | Studio install nằm ở đây |
| `${APPDATA}` | `os.UserConfigDir()` (Roaming) | Chỉ cho user settings |
| `${USERPROFILE}` | `os.UserHomeDir()` | VSCode extension |
| `${PROJECTS_ROOT}` | `$CRAFTLAND_PROJECTS_ROOT` | Per-machine; chưa đặt thì `doctor` `[skip]` các ref project, không fail |

Kiểm tra drift: `go run ./tools/cmd/crafttool doctor` từ repo root.
