# Phase 11.2 Observatory — đo EditorGen chi phí thật, không đoán

Ngày: 2026-12-30. Nhiệm vụ: trả lời bằng số liệu — `GenerateEditorLib` bị gọi
khi nào, tốn bao nhiêu, nằm ở generator con nào — và dựng hạ tầng đo lặp lại
được cho các đợt 11.3+. Ba lớp đo đã triển khai; số liệu per-generator **chưa**
có cho tới khi trial spec được cài vào một session editor thật (quy trình bên
dưới) — báo cáo này ghi rõ đâu là số đo thật, đâu là hạ tầng sẵn sàng.

## Lớp 1 — Số liệu từ log sẵn có (đã có hôm nay)

`%TEMP%/fc-compile-dedupe.log` (21–30/12, tích luỹ qua nhiều phiên):

| Ngày | Số lần regen | min / median / max (ms) |
| --- | --- | --- |
| 2026-12-22 | 170 | 11 / 64 / 3.967 |
| 2026-12-23 | 410 | 0 / 72 / 17.375 |
| 2026-12-24 | 118 | 12 / 36 / 4.542 |
| 2026-12-25 | 108 | 10 / 55 / 8.369 |
| 2026-12-28 | 51 | 9 / 110 / 5.065 |
| 2026-12-29 | 151 | 9 / 64 / 5.228 |
| 2026-12-30 | 5 (tính tới lúc đo) | 22 / 22 / 3.304 |

- Toàn cục: **1.014 lần regen, 0 lần fail**, median 64ms, p90 1.035ms,
  p99 4.542ms, max 17.375ms, mean 419ms.
- Phân bố hai cực rõ rệt: các lần ấm ~10–100ms và các lần lạnh/giây. Các lần
  30/12 cho thấy cùng một session: 3.304ms → 371ms → 22ms → 22ms — lần đầu
  sau khi nạp manager/description đắt hơn hẳn các lần sau.
- Dòng `spawn` trong log chỉ đếm được 19 (log bị giới hạn 1.000 dòng/mỗi lần
  nạp module và định dạng đã đổi theo thời gian) — **không** dùng làm tỉ lệ
  tổng spawn; tỉ lệ phải đo bằng instrumentation ở 11.3.

## Lớp 2 — Trial timing spec (`trial-editorgen-timing`, asar/v2, status trial)

Spec mới trong `asar/v2/catalog/specs/trial-editorgen-timing.spec.json`
(không selected mặc định), đo bằng `performance.now()` từng bước và append
JSONL vào `%TEMP%/fc11-observatory.jsonl`:

- `genstep`: `Clear`, `CollectEditorAliases`, `CollectEditorTuples`, và từng
  generator trong vòng 16 bước của `Generate(e)` (kèm scope là tham số của
  `Generate` — rỗng cho root, tên package cho các lần theo package).
- `gensymbol`: năm generator con của `GenerateSymbolFile` ở root và theo từng
  package (Components/Events/Graphs/Enums/Tuples kèm scope).
- `symbolfile`: toàn bộ `GenerateSymbolFile` tính từ callsite trong
  `GenerateEditorLib`.
- `editorgen`: `header-root` (từ đầu method tới xong lần `GenerateHeaderFile()`
  đầu) và `total` (tới hết `Promise.all` ghi file).

Kiểm chứng đã chạy: strict-build **độc lập trên cả hai frozen baselines**
(0 problems) và **chained sau `publish-route` + `ui-fc-killswitch`** trên cả
hai baseline (variant `fcMode` được áp dụng đúng, parse sạch). Spec đã vào
danh sách `PORTED` của `ported-specs.test.ts` để cổng này không mục theo thời
gian. Chưa cài vào Studio thật trong đợt này (cài trial là quyết định của
người dùng — quy trình ở cuối báo cáo).

## Lớp 3 — Join xuyên suốt (đã chạy được trên log hôm nay)

- `scripts/p11-editorgen-watch.ps1`: watcher 250ms trên
  `<project>/Temp/UGCLanguage/editorGen` (mặc định PVZ), ghi JSONL mỗi lần
  file đổi kèm SHA-256 rút gọn. EditorGen bị xoá+tái sinh mỗi compile nên
  log này cho thấy đúng nhịp ghi thật.
- `scripts/p11-join-observatory.py`: nối dedupe log + trial JSONL + watch
  log + telemetry wrapper theo cửa sổ ±3 giây quanh mỗi dòng `spawn`.
  Đã chạy thử trên log thật 30/12: join được spawn ↔ regen ↔ telemetry
  (purpose/trace đang trống vì binary trong slot chưa có bản telemetry mới —
  sẽ có sau lần cài kế tiếp).
- Compiler: telemetry wrapper giờ ghi thêm `purpose`
  (`FCC_COMPILE_PURPOSE`) và `traceId` (`FCC_TRACE_ID`) nguyên văn từ env do
  app.asar/dedupe gửi xuống; routing không đổi.

## Mạnh mối slot bị ghi đè (11.1, xử lý song song trong đợt đo này)

Watcher slot (`evidence/p11-slot-watch.log`, poll 1s + chụp tiến trình khi
đổi) cho kết quả cụ thể:

- **10:38:52 local**: cả `fccompile.exe` và `fccompile_external.exe` được ghi
  lại cùng một giây (8.497.664 bytes, hash giống hệt nhau, là wrapper của
  mình), hai file `.real.exe` backup không đổi. Sáu giây sau là commit
  `34ee50c` của người dùng — khớp với hook ngoài repo tự chạy
  `install:studio` khi commit, và đường cài đó đi qua `swapInstall` ghi cả
  hai tên slot.
- **Khoảng mất `fccompile_external.exe` (09:56 → 10:19) vẫn chưa có thủ
  phạm:** không có code nào trong repo hay stock xoá riêng file đó
  (uninstall xoá cả hai tên rồi rename backup vào — backup ở đây còn nguyên
  vẹn và vẫn là stock). Ứng viên còn lại: hai lần cài chạy đua nhau, hoặc
  tiến trình ngoài (AV/updater). Watcher v2 vẫn đang chạy để bắt quả tang
  lần tới kèm danh sách tiến trình tại hiện trường.
- Hệ quả thiết kế cần nhớ: Studio chọn binary bằng **sự tồn tại** của
  `fccompile_external.exe` (`existsSync` trong `GetCompilerPath`), nên chỉ
  cần file này mất là mọi compile rơi về `fccompile.exe`. Nếu `fccompile.exe`
  lúc đó cũng là wrapper (như hiện nay) thì không mất chức năng, nhưng
  install dở dang sẽ để lại trạng thái nửa vời khó chẩn đoán.

## Cách thu số per-generator thật (một phiên editor)

1. Tạo candidate thử: copy `asar/v2/catalog` ra thư mục tạm, thêm
   `"trial-editorgen-timing"` vào `selection`, build từ stock thật
   (`app.real.asar`) bằng CLI v2 `--strict`.
2. Cài candidate đó (đường `install:asar` hiện có), khởi động editor, chạy
   ma trận kịch bản: mở project lạnh → chờ load xong; lưu một thay đổi nhỏ;
   thêm một enum/graph; bấm Run hai lần; đóng/mở lại editor.
3. Chạy watcher editorGen song song, rồi
   `python scripts/p11-join-observatory.py --since <mốc bắt đầu>`.
4. Gỡ trial khỏi selection, cài lại candidate production, xoá
   `%TEMP%/fc11-observatory.jsonl` sau khi đã tổng hợp vào báo cáo 11.3.

## Kết quả phiên đo thật đầu tiên (2026-12-30, trial candidate đã gỡ sau đo)

Phiên: Studio khởi động lại với candidate production+trial (`c33c6316…`),
mở PVZ, Run, sửa nhỏ + lưu, Run lại, đóng/mở lại project. Bốn lần
`GenerateEditorLib` được trial ghi trọn vẹn (297 dòng observatory):

| # | Tổng | header-root | symbolfile | trong đó Enums | đuôi ghi file (tổng − header − symbolfile) |
| --- | --- | --- | --- | --- | --- |
| 1 (load, purpose=editor) | 1.264,8ms | 19,8ms | 248,1ms | 232,4ms | **996,9ms** |
| 2 (Run preview) | 554,3ms | 16,1ms | 472,8ms | 453,3ms | 65,4ms |
| 3 (Run sau sửa, bắt đúng mốc 2s) | 152,0ms | 28,8ms | 31,1ms | 3,1ms | 92,1ms |
| 4 (mở lại project) | 104,3ms | 25,0ms | 11,0ms | 2,3ms | 68,3ms |

Đọc số liệu:

- **Header generation không phải nút thắt.** Cả 16 generator + collector
  cộng lại ở mức vài ms mỗi scope; `header-root` (gọi `GenerateHeaderFile()`
  đầu tiên trọn vẹn) chỉ 16–29ms kể cả lạnh.
- **`GenerateEnumsSymbol` là phần đắt của symbol file khi lạnh** (232ms,
  453ms) rồi rớt xuống ~3ms khi ấm — lazy-load lần đầu của resource
  settings/description, không phải chi phí tính toán ổn định.
- **Đuôi ghi file bất định lớn:** lần đầu ~997ms cho ~230KB qua năm lần
  `WriteFile` bất đồng bộ; các lần sau ổn định 65–92ms. Nguyên nhân lần đầu
  chưa chứng minh (ứng viên: hàng đợi ghi của editor/AV quét file mới) —
  ghi rõ là **giả thuyết**, cần lặp lại để khẳng định.
- **Khoảng trống ~2s cạnh nút Run (10:51:52 → spawn 10:51:54)** phân rã
  thành: tiền xử lý phía Build service (SaveProject + các pha export trước
  `exportFCG`) chiếm phần lớn; regen của lượt đó chỉ 152ms (kết thúc
  10:51:54,618) và compiler spawn ngay sau (~90ms kể cả tính dedupe key).
  Bản thân wrapper emit của lượt đó mất 1.461ms (telemetry). Kết luận:
  độ trễ cảm nhận trước dòng `$ …fccompile_external.exe` **không nằm ở
  compiler hay regen**.
- Watch editorGen cho thấy các lần regen ấm ghi lại **nội dung y hệt**
  (hash từng file không đổi qua các lần ghi 10:50–10:51) — ứng viên tối ưu
  trực tiếp: bỏ qua `WriteFile` khi nội dung không đổi (đo ở 11.3; kỳ vọng
  tiết kiệm phần lớn của đuôi ghi file mỗi compile ấm).
- Hai đợt ghi lúc 10:50:22 và 10:50:30 (mở lại project) không có dòng
  `total` tương ứng trong trial cũng như dòng regen trong dedupe log —
  chưa giải thích được theo quan sát hiện tại; ghi vào 11.3 để truy vết
  bằng trace ID (trial hiện chưa phát `FCC_TRACE_ID`, xem hạn chế dưới).
- Purpose đã vào telemetry từ lượt thứ ba trở đi (binary trong slot được
  hook tự cài lại lúc 10:51:11 — cùng cơ chế đã ghi ở 11.0); `traceId` vẫn
  trống trong mọi lượt vì `fcTrace` chỉ được cấp bởi focus-probe của trial
  v1 cũ, bản v2 chưa có nguồn phát trace.

## Câu hỏi còn mở sau đợt này

- Trong các lần regen vài giây, thời gian nằm ở `CollectEditor*` (manager
  state), ở một generator con cụ thể, hay ở bước ghi file? (Lớp 2 sẽ trả lời
  sau một phiên đo thật.)
- `GenerateEditorLib` được gọi thừa bao nhiêu lần cho một thao tác người dùng
  (save + run + import registration đều gọi trực tiếp, ngoài đường compile)?
- Folder editorGen bị xoá toàn bộ mỗi compile có phải là chi phí đáng kể
  không, hay chỉ là vài lần ghi file nhỏ?
