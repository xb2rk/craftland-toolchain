# Phase 11.6 Editor Guard — quyết định sau bằng chứng 11.1–11.5

Ngày: 2026-12-30. Phạm vi: đánh giá lại các guard chặn đường compile nguy
hiểm (publish/build/contextless) và đường cài (installer hash guard, slot
backup, deploy runtime) trên nền bằng chứng động của 11.1–11.5, không sửa
theo cảm tính.

## Quyết định

| Guard | Quyết định | Lý do / bằng chứng |
| --- | --- | --- |
| Publish/build mặc định đi stock | **Giữ nguyên** | Chứng minh động 14:01/14:04 30/12/2026 trên baseline `1.20.4830487`: label tới wrapper đúng (`publish`/`build`) và ra `stock-direct`. Dangerous mới được phép trả lời bằng compiler ta |
| Dangerous consent một-file ở slot | **Giữ nguyên** | Cần đồng thời mode dangerous + `dangerousEnabled:true` trong `fcwrap.json` **ngay cạnh binary slot** (project config không thể tự consent) + allowlist. Đủ mạnh cho desktop setup; siết thêm chỉ thêm ma sát mà không đổi mô hình rủi ro |
| Contextless (kind rỗng) ở wrapper mode serve | **Giữ nguyên (quyết định tường minh 30/12)** | Mọi đường trong Studio đều có label hoặc default `editor` ở `CompileInternal`; publish/export mang `-c` delegate. Serve kind rỗng chỉ còn là bề mặt CLI dev (đã đo: repro thẳng binary compile được). Row telemetry của nó nhận diện được bằng vắng kind/purpose/trace/editor |
| Default contextless `fcMode='editor'` phía app.asar | **Giữ nguyên** | Cùng lý do trên; đổi sang stock sẽ làm mọi đường editor/load/autosave rơi về stock mà không có đường publish nào thiếu label đã quan sát |
| Autosave compile | **Smart guard vào production** (`ui-save-compile-guard`) | Skip auto-compile khi save không chạm file script-affecting; fallback compile như stock khi dirty state không đọc được. Suppress vô điều kiện giữ dạng trial opt-in (`ui-autosave-no-compile`) vì sẽ làm run nobuild ăn output cũ sau sửa script. Bằng chứng nhu cầu: editor-compile nền ~10 phút/lần, phần lớn L3-hit 35–58ms nhưng có đợt miss 1,4–2s và đua với Run foreground |
| Installer hash guard (fail-closed theo `tools/stock-hashes.json`) | **Giữ nguyên, thêm runbook update** | Mỗi lần Studio update là quy trình: freeze stock mới → đăng ký baseline + dispositions → re-pin hash → cài. Đã làm một lần cho `1.20.4830487` (commit `8e57126`); tự động hoá phần freeze/re-pin là việc nhỏ, duyệt dispositions vẫn cần người |
| Deploy `_patchmods` runtime | **Gộp vào installer, chủ sở hữu là crafttool** | Từ 11.6, `Invoke-AsarInstall` tự sync runtime qua `crafttool patchmods sync --allow-live --apply` (Go port của v1 loader-sync, ngữ nghĩa giữ nguyên) + verify hash `compile-dedupe.js`. Bản đầu dùng tạm v1 CLI và lỗi trên checkout tươi không có `v1/dist` (báo lỗi 30/12 từ máy `E:\New folder\...`) — đã thay bằng bản Go cùng đợt, đường cài không còn phụ thuộc `asar/v1` (v1 chỉ còn vai trò parity oracle trong test) |
| Post-install verify | **Fail cứng khi lệch hash** | Candidate ≠ app.asar đã áp, hoặc runtime lệch nguồn → installer fail thay vì log rồi thôi |

## Trạng thái gate của phase

- Ma trận caller: tĩnh toàn bộ (11.0 §4) + động cho Run/preview, editor/load,
  autosave, Publish, ExportPackage/prebuild (11.1). Còn mở nhỏ: manual-direct
  và CheckWords chưa có bằng chứng động riêng (cùng default contextless→`editor`).
- Không còn đường publish contextless mơ hồ trong các đường đã quan sát;
  bề mặt còn lại duy nhất là kind rỗng ở tầng wrapper, đã chốt giữ.
- No-op regen/L3: identity theo 11.4; autosave no-op nay bị smart guard cắt
  ở nguồn khi save không chạm script.
- Publish/build mặc định stock trừ dangerous tường minh: đúng như thiết kế,
  có telemetry đối chứng.
- Mọi thay đổi guard có test trên candidate build từ stock hash đã pin:
  smart guard strict-build sạch trên cả ba baseline đóng băng
  (`50f8678c…`, `32d0f0d4…`, `217919f5…`), parity v1↔v2 xanh.
