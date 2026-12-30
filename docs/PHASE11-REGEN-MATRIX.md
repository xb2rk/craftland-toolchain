# Phase 11.3 Regen Matrix — cái gì churn, cái gì ổn định, dedupe/L3 nhìn thấy gì

Ngày: 2026-12-30. Nguồn chính: phiên đo thật 10:49–10:59 (trial candidate
trong RAM từ 10:48:58, app.asar trên đĩa đã khôi phục production) cộng các
addendum quan sát tiếp lúc 11:02–11:14 trong cùng phiên
(`%TEMP%/fc11-observatory.jsonl`, `fc11-editorgen-watch.jsonl`,
`fc-compile-dedupe.log`, telemetry wrapper, snapshot symbol).
Xem `docs/PHASE11-OBSERVATORY.md` cho chi phí từng generator; file này trả
lời câu hỏi **identity**: regen nào đổi nội dung thật, dedupe key và L3 của
compiler có nhìn thấy đổi đó không.

## Kết quả đo được ngay trong phiên 11.2

### Hash từng file qua mọi đợt ghi (watcher 250ms)

| Mốc (local) | Nguồn đợt ghi | EditorGenLib.fcc (+3 file .fcc phụ) | EditorGenSymbol.json |
| --- | --- | --- | --- |
| 10:37 → 10:47:54 | session cũ (RAM pre-trial) | `EE33FD56` (không đổi) | `A85E2247` (không đổi) |
| 10:49:31 | seg1, purpose=editor, lạnh | `EE33FD56` | `752CF6D4` |
| 10:49:42 | seg2, purpose=preview | `EE33FD56` | `3ED9CC4E` |
| 10:50:22 | **không có** segment trial / dòng regen dedupe | `EE33FD56` | `A85E2247` |
| 10:50:30 | **không có** segment trial | `EE33FD56` | `3ED9CC4E` |
| 10:51:54 | seg3, preview sau sửa+save | `EE33FD56` | `3ED9CC4E` |
| 10:53:08 | seg4, preview | `EE33FD56` | `3ED9CC4E` |
| 10:56:00 | **không có** segment trial | `EE33FD56` | `A85E2247` |
| 10:56:06 | **không có** segment trial | `EE33FD56` | `3ED9CC4E` |
| 10:59:31 | seg5, purpose=editor | `EE33FD56` | `665C2C52` |

Đọc số liệu:

- **Bốn file `.fcc` không bao giờ đổi nội dung** trong toàn bộ phiên —
  kể cả qua sửa script + save + reopen. Mọi `WriteFile` vào chúng là ghi
  lại byte y hệt; đuôi ghi file ấm 38–92ms (11.2) phần lớn là việc này cộng
  với symbol.
- **`EditorGenSymbol.json` churn giữa một tập nhỏ giá trị hash tái diễn**:
  `A85E2247` và `3ED9CC4E` xuất hiện lại đúng nguyên văn ở các mốc cách xa
  nhau (kể cả khác session với A85E lúc 10:37 vs 10:50/10:56). Churn không
  phải random liên tục từng byte — nó là một thành phần rời rạc nào đó nhận
  vài trạng thái. Thành phần cụ thể đang chờ diff snapshot để chốt tên
  (ứng viên nhìn thấy trong file hiện tại: `NameSpace.Name` chuỗi 8 ký tự
  kiểu random, graph ID dạng `<stem>.<random-tail>`, và các
  `EDITOR_GEN_RESOURCE_REGISTERATION_ID*` đã biết).
- Seg3 (sửa xong chạy lại): symbol **không đổi** (`3ED9→3ED9`) — sửa thân
  script không làm symbol churn đợt đó. Seg5 (10:59, editor-purpose, không
  có sửa đổi nào được báo cáo trong lúc đo): symbol đổi sang giá trị mới
  `665C2C52` — churn không kèm thay đổi ngữ nghĩa quan sát được.

### Dedupe key (12 ký tự đầu trong log) và L3

| Seg | purpose | key | symbol hash cuối | emitMs (telemetry) |
| --- | --- | --- | --- | --- |
| 1 | editor | `0f453b4b47c0` | `752CF6D4` | 1524 |
| 2 | preview | `26c53b723829` | `3ED9CC4E` | 1272 |
| 3 | preview | `066f04ff017f` | `3ED9CC4E` | 1461 |
| 4 | preview | `238330aff404` | `3ED9CC4E` | 1316 |
| 5 | editor | `62699415433c` | `665C2C52` | 1063 |

- **Trong 5 segment đầu không có dedupe hit nào** (mọi compile đều spawn;
  log chỉ có dòng `spawn`, không có hit), và **không có L3 hit**: emitMs
  luôn ~1,0–1,5s. Telemetry không có field hit/miss riêng — emitMs là
  thước gián tiếp hiện tại. (Addendum 11:14 bên dưới ghi nhận cặp spawn
  đầu tiên khớp L3 hit.)
- Key đổi ở cả seg3→seg4 dù symbol sau chuẩn hoá registration-ID và mọi
  file editorGen đều giống hệt: phần key còn lại là exe content + argv/cwd
  + fcconfig + stamp `.fcg/.fcc/.ecad` trong Assets/packages. Ứng viên cho
  seg4: stamp packages đổi khi reopen (chưa chứng minh — cần ghi từng phần
  key, xem hạn chế ở cuối).
- Nhắc lại thiết kế đã có (`asar/v2/runtime/modules/compile-dedupe.js`):
  mọi regen đều vô hiệu memoize (epoch), nên hit chỉ xảy ra cho các call
  chồng lấn không kèm regen ở giữa. Chuỗi Run→Run cách nhau luôn regen
  trước khi spawn nên **memoize theo thiết kế không bao giờ trúng** trên
  đường compile chính; giá trị thật của module là coalesce + serialize
  các call đua nhau (save-triggered vs Run). L3 phía compiler là lớp
  memoize có thể trúng giữa hai lần Run — trong 5 segment đầu chưa trúng
  vì key L3 chứa semantic digest của snapshot gồm cả EditorGen đã chuẩn
  hoá một phần; đối chiếu chi tiết thuộc 11.4.

### Các đợt ghi "mồ côi" (không có dòng trial/dedupe)

10:50:22, 10:50:30, 10:56:00, 10:56:06: editorGen bị ghi lại nhưng không có
`total` của trial và không có dòng `GenerateEditorLib took` trong dedupe
log. Trial chỉ patch leaf editorview; các view khác (gameview/debugView
mang bản copy riêng của host class) hoặc một instance thứ hai là ứng viên
chưa chứng minh. Đợt 10:56 rơi vào khoảng slot `fccompile_external.exe`
đang là stock (10:55:50–10:58:30 theo slot watcher) — cũng chưa rõ nhân
quả. Chốt các đợt mồ côi cần trace ID xuyên view (11.5) hoặc patch mọi bản
copy của host class trong candidate đo.

## Addendum: bão regen 11:02:33–11:02:47 (quan sát tình cờ, cùng phiên)

Ngay khi dựng snapshot watcher, editor vào một vòng lặp regen thuần:
**38 lần `GenerateEditorLib` liên tiếp trong ~14 giây** (mỗi lần 56–138ms,
cách nhau 0,1–0,7s), **không kèm một lần spawn compile nào** (dedupe log:
38 dòng `took`, 0 dòng `spawn`). Tác nhân đã được người vận hành xác nhận
là **import assets/prefabs mới**: loạt `Assets/Prefabs/Monsters/BaseModel/*.prefab`
ghi lúc 11:01:44–11:02:24 ngay trước mốc 11:02:33. Một storm thứ hai lặp
lại cùng khuôn mẫu lúc 11:06:05–11:06:27 (40 lần regen, 0 spawn) sau loạt
`Assets/Prefabs/Plants/**` ghi 11:05:34–11:06:02 — import resource là
scenario resource-add mà không cần dựng thủ công.

Snapshot symbol trong suốt vòng bão cho thấy **cơ chế churn đã lộ mặt**:

- Mọi cặp snapshot liên tiếp chỉ khác đúng **một leaf**:
  `FileSpaces[0].Symbol.Enums[2].Items` của enum `EResPrefab`
  (ID `-673074` ổn định tuyệt đối; diff tool phân loại `structure` vì độ
  dài list đổi).
- Qua cả hai storm, số item chỉ giảm đơn điệu: 223 → 205 → … → 185 →
  184 → … → 145, **không có item nào được thêm** ở bất kỳ cặp liên tiếp
  nào; item bị loại theo cụm có thứ tự (`BaseModel_*`, rồi `Plant_0_*` …
  `Plant_11_*`). Mỗi snapshot ít hơn là **tập con đúng nguyên văn** của
  snapshot trước — danh tính từng item ổn định, chỉ **tập thu thập được**
  thay đổi. Một item bị loại (`BaseModel_1_2`) vẫn tồn tại trong file
  prefab nguồn (`Monster_1.2.prefab`), nên đây không phải xoá file nguồn:
  producer/registration state mất dần item trong lúc import (khớp với
  `GenerateEnumsSymbol` lạnh 232–453ms ở 11.2; cơ chế lazy-load cụ thể
  vẫn là giả thuyết chưa chứng minh). Lượt editor compile lúc 11:09:31
  sau storm giữ nguyên trạng thái 145 item (hash cuối không đổi) và vẫn
  spawn compile bình thường.
- `NameSpace.Name` (`u61z4Fw9`) **không đổi** qua toàn bộ bão — ứng viên
  churn ban đầu bị loại cho cặp này.

Hệ quả cho 11.4: ổn định hoá symbol trước hết phải xử lý **tính đầy đủ
không xác định của collection** (producer thu thập được bao nhiêu resource
tuỳ nhịp nạp), không phải random ID. Hash tái diễn ở bảng trên là các
trạng thái tập con lặp lại.

### Addendum 11:14:32–11:14:46 — giá trị UI enums được điền đầy; cặp preview khớp L3 hit

Trong mọi snapshot storm, các enum UI resource còn ở trạng thái placeholder:
`EResUI` 49 item với `Value=""`, và 325 giá trị số của các UI sub-enum đều
bằng 0. Lượt regen preview 11:14:32 (sau khi `BaseModel_9_0.prefab` và
`ZombieVisualData.csv` được ghi lúc 11:13:35) giữ nguyên `EResPrefab` ở
145 item nhưng điền đầy toàn bộ các giá trị đó (hash `55267854…`): diff với
snapshot cuối storm là **374 leaf** (49 `value` chuỗi của `EResUI` + 325
`numeric-id` của các UI sub-enum). Diff với snapshot đầu storm (223 item)
là 375 leaf. Lượt regen thứ hai lúc 11:14:46 tạo ra symbol **y hệt**
(không có snapshot mới; hash hiện tại vẫn `55267854…`).

Cặp spawn preview 11:14:32 / 11:14:46 mang cùng dedupe key
(`72431f361c90…`): cả hai đều spawn thật (regen ở giữa vô hiệu memoize của
dedupe như thiết kế), nhưng wrapper `emitMs` rớt 1377 → **50ms** — khớp
L3 hit phía compiler. Telemetry chưa có field hit/miss nên đây là suy luận
có căn cứ, không phải nhãn tường minh. Đây cũng chính là kịch bản
"Run lại không đổi gì" mà không cần phiên đo dựng sẵn: lần đầu trượt vì
symbol vừa chuyển trạng thái registration, lần hai trúng L3.

Hệ quả bổ sung cho 11.4: tính đầy đủ của producer không chỉ là *tập item*
của `EResPrefab` mà còn là *giá trị item* của toàn bộ resource enums
(blank/0 → giá trị thật tuỳ trạng thái registration lúc regen).

## Ma trận kịch bản 11.3 — trạng thái

| Kịch bản | Trạng thái | Ghi chú |
| --- | --- | --- |
| Cold load (lần đầu sau mở editor) | DONE (seg1) | 1.265ms; đuôi ghi ~997ms |
| Run preview ngay sau load | DONE (seg2) | Enums lạnh 453ms |
| Sửa thân script + save + Run | DONE* (seg3) | *file sửa không được ghi lại tên; symbol không đổi, key đổi (stamp nguồn) |
| Đóng/mở lại project | DONE (seg4) | symbol ghi lại y hệt; key vẫn đổi — nguyên nhân chưa tách được |
| Editor-purpose compile không sửa gì | DONE (seg5) | symbol đổi giá trị mới — churn không ngữ nghĩa |
| Thêm resource (import prefab/asset) | DONE (quan sát) | hai storm import 11:02 và 11:06; EResPrefab chỉ mất item, không thêm |
| Thêm/xoá enum/component/event/graph từng loại | SKIP có chủ đích | không cần cho quyết định identity 11.4: schema/producer của từng nhóm đã inventoried ở 11.0, diff classifier đã sẵn sàng bắt các thay đổi này cơ hội khi phát sinh thật |
| Đổi tên project | SKIP có chủ đích | thao tác phá vỡ project thật; `NameSpace.Name` đã chứng minh ổn định qua các storm và không suy ra được từ tên thư mục — nếu 11.5 cần, đo trên bản copy project |
| No-op regen loop ngoài đường compile | DONE (quan sát) | bão 38 lần/14s lúc 11:02:33 + 40 lần/22s lúc 11:06:05, 0 spawn; bằng chứng EResPrefab ở addendum |
| No-op Run ×2 liên tiếp (không save ở giữa) | DONE (quan sát) | cặp preview 11:14:32/11:14:46 cùng dedupe key, symbol lượt hai y hệt lượt một; dedupe vẫn spawn (regen vô hiệu memoize) nhưng emitMs 1377→50ms khớp L3 hit |

## Hạ tầng đo (giữ lại cho các đợt sau)

- `scripts/p11-symbol-watch.ps1` — chụp `EditorGenSymbol.json` vào
  `%TEMP%/fc11-symsnaps/<ts>-<hash8>.json` mỗi khi hash đổi và file đã
  ổn định qua 2 poll; index JSONL kèm full hash + dung lượng. Snapshot đầu
  tiên (`665C2C52`, trạng thái 10:59) đã chụp lúc dựng watcher.
- `scripts/p11-symbol-diff.py` — diff cấu trúc hai snapshot, phân loại
  từng leaf khác: `registration-id` (hậu tố
  `EDITOR_GEN_RESOURCE_REGISTERATION_ID`), `dotted-random-id` (cùng stem,
  khác đuôi random), `namespace-name`, `numeric-id`, `order-only`,
  `value`, `structure`. Chạy `--all` để diff mọi cặp liên tiếp.
- Các kịch bản tay còn lại đã quyết định skip (bảng trên): khi người dùng
  thao tác thật phát sinh đúng các thay đổi đó (thêm/xoá symbol, đổi tên
  project trên bản copy), watcher tự chụp và
  `python scripts/p11-symbol-diff.py --all` phân loại được ngay, không cần
  phiên đo dựng sẵn.

## Hạn chế đã biết (ghi để 11.4/11.5 xử lý, không tự suy diễn)

- Chưa tách được phần key đổi ở seg4 (cần từng phần của dedupe key trong
  log — hiện chỉ có 12 ký tự đầu của digest).
- Chưa có L3 hit/miss field trong telemetry; emitMs là thước gián tiếp.
- Các đợt ghi mồ côi chưa quy được cho view/instance cụ thể.
- Tên file script đã sửa ở seg3 không được ghi; các phiên sau phải ghi
  tên file + thao tác + mốc giờ kèm theo log.
