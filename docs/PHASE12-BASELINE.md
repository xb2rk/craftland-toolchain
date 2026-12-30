# Phase 12.0 Baseline — chuỗi index → project → editor → Run → gameview đo thật

Ngày: 2026-12-30, phiên 15:36–15:49 local trên PlantsVsZombiesFCC, candidate
production + lifecycle probe (`trial-lifecycle-timing`, `e54ce037…`).
Probe: entry-init từng window, project-load start/end, project-loaded
event, `RunGame` mở cửa sổ, `_OnBuild`, mọi `WrapSpan`/`WrapTransaction`
(exportFCG/scene/UI/loc/resource, visit/atlas/strategy, finalExport,
upload/applyForServer, tx:build) về `%TEMP%/fc12-lifecycle.jsonl` (190 dòng),
join với dedupe log + telemetry bằng `scripts/p12-join-lifecycle.py`.

Caveat kiểm soát phiên: người dùng làm việc thật giữa các run (sửa scene,
đóng/mở project) nên input giữa các run không giống hệt — số liệu dưới đây
là phân bố quan sát, không phải A/B có kiểm soát. Lần build 15:44 bị abort
dở dang bởi thao tác đóng/mở project, loại khỏi thống kê. Thư mục cache
bị thay giữa phiên (xem Finding 4) nên telemetry của phần lớn run bị mất;
span durations từ probe là nguồn chính.

## Cold launch + project load

| Mốc | Thời gian (local) | Delta |
| --- | --- | --- |
| main entry-init | 15:36:09.048 | — |
| index entry-init | 15:36:09.919 | +0,87s |
| editorview entry-init | 15:36:13.800 | +3,88s |
| project-load-start | 15:36:18.548 | +4,75s (gồm thời gian người dùng bấm mở project — cận trên) |
| project-load-end | 15:36:40.889 | **LoadProject = 22.341ms** |
| load compile (spawn editor) | 15:36:42.510, span:compile 2.529s | regen 2.263ms |

Mở lại project (15:44): editor entry-init → load-start +4,6s (thao tác
người dùng), **LoadProject = 13.953ms**, load compile span 1.857s.

## Các lần Run (tx:build và các span con chính, ms)

| Run (giờ local) | tx:build | exportFCG (trong đó compile) | visit | atlas | strategy | resourceExport (cha) | finalExport | upload+applyForServer | rungame-window | debugview entry→loaded |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 15:36 lần đầu | **31.774** | 1.796 (388) | 13.490 | 9.295 | 1.918 | 24.907 | 4.760 | 584+2.461 | 1.176 | 10,28s |
| 15:38 | 18.490 | 1.451 (522) | 2.291 | 4.766 | 2.653 | 11.003 | 4.901 | 1.487+3.276 | 1.210 | 8,19s |
| 15:41 | 15.439 | 3.209 (1.733) | 2.356 | 4.085 | 1.366 | 8.776 | 2.621 | 699+1.958 | 1.178 | 9,17s |
| 15:46 | 19.149 | 1.906 (404) | 2.422 | 9.663 | 1.550 | 13.915 | 2.910 | 765+2.074 | 1.036 | 8,09s |
| 15:48 | 9.141 | 2.047 (414) | 2.025 | 691 | 1.420 | 4.337 | 2.455 | 518+1.504 | 1.064 | 10,79s |
| 15:49 | 9.693 | 2.666 (1.746) | 1.865 | 678 | 1.469 | 4.239 | 2.533 | 554+1.525 | 1.098 | 8,59s |

Median warm (5 run sau lần đầu): tx:build **15.439ms** (9.141–19.149),
exportFCG 2.047ms, visit 2.291ms, atlas 4.085ms, strategy 1.469ms,
resourceExport 8.776ms, finalExport 2.621ms, upload+applyForServer ~2,7s
cộng lại, rungame-window ~1,1s ổn định.

## Findings

1. **Chi phí Run nằm ở export tài nguyên, không phải compiler.** exportFCG
   (kể cả compile spawn) chỉ ~2s median trong tx:build warm ~15,4s. Cụm
   resourceExport (visit → meshCombine → atlas → strategy, chạy tuần tự
   theo span) + finalExport (~2,6s) + upload/applyForServer chiếm phần lớn.
2. **Cold penalty tập trung ở visit/atlas:** visit 13,5s lần đầu → ~2s warm;
   atlas 9,3s → 0,7–9,7s (biến thiên theo tập tài nguyên dirty từng run,
   không đơn điệu theo thời gian).
3. **Hộp đen lớn nhất: debugview/gameview client load.** Từ debugview
   entry-init tới project-loaded-event mất **8,1–10,8s mọi run, không ấm
   lên**. Các probe 6907 (BUS slave `loadProject`/env-ready) **không bao
   giờ bắn** trong Run thường — đường `loadData` song song hoá sẵn có
   (mesh/bus/pvr trials) nhắm vào BUS preview, không phải đường Run chính.
   12.1 phải probe lại đường load phía client (loadFiles/scene load trong
   debugview) trước khi quyết định tối ưu gì.
4. **Telemetry bị đứt do thao tác cache của người dùng (đã xác nhận):**
   người dùng copy thư mục cache sang `cache_failed/` để backup trong lúc
   debug một session khác bị lỗi cache, nên telemetry bị phân mảnh giữa
   hai thư mục và run 15:49 là `cache=miss` trên cache lạnh mới. Không có
   code path nào trong repo tự tạo `cache_failed` (grep 0 hit). Baseline
   này dựa vào span durations thay thế; join script đọc cả hai thư mục.
5. **Smart guard (partial):** trong toàn phiên chỉ có hai editor-spawn,
   đều ngay sau hai lượt project-load; không có editor-compile nền nào
   ngoài load. Không có `.fcg` nào có mtime mới trong cửa sổ phiên, nên
   nhánh "sửa script + save → vẫn compile" chưa được tách riêng — cần một
   phiên có ghi mốc thao tác để chốt.
6. Entry-init cho thấy editorview window được tạo ~4,8s sau main dù project
   chưa mở (cửa sổ editor dựng sẵn chờ openProject) — phần boot tối đa
   hoá bằng việc mở cửa sổ song song, không phải tuần tự.

## Phiên 2 (probe v2, 15:55–16:09): ruột LoadProject và phía debugview

Probe v2 thêm mốc pha bên trong `loadProject` dùng chung cho cả editor
lẫn debugview (phân biệt bằng entry href), `loadFiles` có đo thời lượng,
và `debug-loadproject-start/end`. Kết quả chính:

- **Debugview load = cùng một `LoadProject`** như editor (không phải hộp
  đen riêng): vào ra theo cùng trình tự pha, `loadFiles` chỉ ~3ms,
  tuples ~0,2ms. Thời gian 7,4–12,5s của nó là các pha dưới đây chạy lại
  trong cửa sổ debug.
- Pha chiếm ưu thế ở mọi lần load là **`loadLastExistingFiles`**:
  editor 6,8s (lần 1) và 8,5s (mở lại project 16:01) trong tổng
  LoadProject 11,6s/15,3s; debugview 3,6–6,1s trong tổng 7,4–12,5s.
  Các pha còn lại: loadPackage-fire 1,1–3,4s, official libraries
  0,3–1,4s, importFolder assets 1,0–2,2s, đoạn sau imports ~1,1s.
  Đây là ứng viên tối ưu load số một cho 12.2 (đọc lại last-existing
  files mỗi lần mở project/debug window).
- **Smart guard — verdict từng nhánh:** (a) lưu UI 15:59: không có
  editor-spawn/regen nào trước Run kế tiếp 15:59:11 → khớp nhánh skip.
  (b) sửa comment `Server_PlayerTeleport.fcg` (file ghi 16:07:59): không
  có editor-spawn autosave nào trước Run preview 16:08:03 (key đổi vì
  stamp nguồn đổi, compile miss 1.250ms). Tức nhánh script cũng không
  phát sinh autosave-compile quan sát được — có thể do file đã được ghi
  sạch dirty trước `BeforeSave`, hoặc guard bỏ qua nhầm; log hiện tại
  không tách được hai khả năng. Chưa chốt nhánh script; cần một phiên
  sửa-trong-editor-chưa-lưu-file rồi save project để phân định.
- Run 16:08 là ngoại lệ atlas: `span:atlas` 26,5s, tx:build 40,2s (cache
  atlas lạnh sau loạt churn thư mục cache) — minh hoạ atlas là biến
  thiên lớn nhất theo trạng thái cache, không theo thời gian ấm đều.

## Phiên 3 (probe v3, Steal-An-Egg + PVZ): import lặp lại là nút thắt mở project

Thêm probe `llf-start/prepared/done` và log import chậm >30ms kèm thời
gian chờ `_importSingleMutex`. Steal-An-Egg (1.594 FBX, meta đã có sẵn)
mở ba lần trong phiên — các lần mở chồng lấn nhau (mở PVZ song song lần
thứ ba) nên số tuyệt đối có nhiễu tranh chấp CPU, thứ hạng nguyên nhân
thì ổn định:

| Lần mở Steal-An-Egg | LoadProject | `ve()` prepared | vòng llf (importSingle tuần tự) | importFolder assets |
| --- | --- | --- | --- | --- |
| 09:17Z lần đầu trong phiên | 56,5s | (trước cửa sổ trích) | **48,6s** | ~3,7s |
| 09:22Z | 36,8s | 0,6s | 3,3s | **~29,5s** |
| 09:25Z | 39,5s | 1,6s | **~28s** | ~3s (chồng lấn mở PVZ) |

Tổng hợp 195 lần import chậm (>30ms) trên mọi lần mở trong phiên:

| Đuôi | Số lần chậm | Tổng | Median | Max |
| --- | --- | --- | --- | --- |
| `.gif` | 66 | **34,4s** | 550ms | 1.028ms |
| `.fab` | 28 | **30,6s** | 234ms | **9.597ms** (`BallHit.fab`, lặp lại 9,1s và 9,6s ở hai lần mở) |
| `.ogg` | 15 | 3,6s | 194ms | 362ms |
| `.mat` | 46 | 2,6s | 49ms | 222ms |
| `.fbx` | 17 | 1,4s | 67ms | 267ms |

Kết luận trái với giả thuyết ban đầu: **FBX khi đã có meta thì rẻ** (median
67ms); chi phí mở project là import tuần tự qua mutex của một tập file
không bao giờ "ổn định" — `.gif` sprite (~0,55s/file) và `.fab` (tới
9,6s/file) bị import lại ở các lần mở sau, luân phiên xuất hiện ở pha
llf-loop và pha importFolder tuỳ trạng thái `projectFiles`. Trường hợp
cold thật (chưa có meta/Temp) chưa đo trong phiên này — cần thí nghiệm
copy project bỏ Temp/meta; kỳ vọng tệ hơn nữa vì thêm tạo meta +
convert lần đầu.

Về build/export: các lần exportFCG của Steal-An-Egg qua đường
`kind=build` (stock-direct, argv `-c`) có `span:compile` tường 26–27s
(bao gồm chờ hàng đợi dedupe + regen + stock compile) trong khi các lần
Run preview của PVZ qua wrapper là 0,4–1,7s. Người dùng quan sát tiến
trình build-zip kẹt 0% và nút X không có tác dụng: cancel của Build
service chỉ được kiểm tra giữa các pha (`isCanceled` + yield giữa pha),
nên một pha dài (stock compile, atlas, đóng gói zip ở main process)
không dừng được bằng X; StopRunGame chỉ giết client. Không còn tiến
trình compiler treo nào tại thời điểm kiểm tra (16:31). ExportPackage
trên PVZ hoàn tất bình thường (log 16:26:57, collected 2232 gfiles).
Ứng viên UX cho 12.x: truyền cancel xuống tiến trình con / pha dài và
hiển thị tiến độ theo span thật thay vì 0% câm.

## Phiên 4 (probe v3, cold Steal-An-Egg không Temp/Cache): convert FBX tuần tự

Người dùng xoá `Temp` + cache của Steal-An-Egg (file `.meta` trong Assets
vẫn nguyên, 2.458 file) rồi mở project hai lần liên tiếp, tự tắt cả hai
lần vì quá chậm (đĩa ~0MB/s). Cả hai lần đều chết trong pha
`importFolder` — `lp-assets-imported` không bao giờ tới. Vì `projectFiles`
trống khi thiếu Temp, `loadLastExistingFiles` thoát gần như ngay (1–4s)
và toàn bộ chi phí dồn vào importFolder → `importSingle` từng file qua
mutex. Tổng hợp các lần import chậm >30ms:

| Lần chạy | Cửa sổ | FBX chậm | TB median | Tới được |
| --- | --- | --- | --- | --- |
| Lần 1 (16:35:55–16:40:14 local) | 259s | 286 file, tổng 254,3s | 851ms | `Meshes/BiomeDecorations/CandyLand/Mint_B_03.fbx` |
| Lần 2 (16:40:24–16:43:03 local) | 159s | 153 file, tổng 138,7s | 847ms | `Meshes/BiomeDecorations/NatureForest/Shrub_Btm_B_03.fbx` |

- Lần 2 bắt đầu đúng chỗ lần 1 dừng (các file đã convert được giữ trong
  Temp tái tạo) — tức cold mở project là **bài toán cộng dồn theo file**,
  dừng giữa chừng không mất phần đã convert.
- Quy mô thật: Steal-An-Egg có **797 FBX** (số 1.594 trước đó là đếm trùng
  do glob không phân biệt hoa thường trên Windows). Ngoại suy tuyến tính
  theo median 850ms/FBX: riêng FBX ≈ 11 phút cold, chưa kể các loại file
  còn lại. Đĩa ~0MB/s vì công việc là spawn tiến trình convert từng file
  nhỏ, tuần tự một lõi — không phải tắc đọc đĩa.
- Đây là chi phí cold-init thật, khác hẳn warm-open ở phiên 3 (FBX có
  cache thì 67ms). Hai đường tối ưu tách bạch: (a) song song hoá convert
  FBX (phá vỡ tính tuần tự của `_importSingleMutex` cho các file không
  tranh chấp cây GFile), (b) giảm overhead spawn từng file nếu converter
  hỗ trợ batch. Cả hai cần trial spec + đo lại cold bằng đúng thí nghiệm
  này (xoá Temp/Cache trên bản copy).

## Phiên 5 (probe v4 aggregates + cold chạy hết): tổng theo loại file và bẫy tiến độ 52%

Probe v4 cộng dồn mọi lần `importSingle` theo đuôi file (kể cả file
nhanh) và xả ở cuối llf/imports. Hai bức tranh tách bạch:

**Cold Steal-An-Egg (xoá Temp/Cache, để chạy hết):** một lần
`LoadProject` kéo dài **1.018,9s** trong đó pha importFolder đóng góp
~998s và tổng thời gian importSingle đo được là **990,3s**, gồm:
FBX 797 file / 725,5s (TB 910ms — đã gồm sinh LOD0–3), PNG 640 file /
225,3s (TB 352ms), GIF 19 / 20,2s, JPG 4,6s, MP3 4,1s, FAB 3,1s.
Đây là lần cold đầu tiên được đo trọn vẹn (các lần trước người dùng
tắt giữa chừng; các file đã convert được giữ lại nên cold là cộng dồn
theo tiến độ duyệt cây thư mục).

**Warm PVZ (mỗi lần mở, pha llf):** PNG 782 file / 2,4–3,0s (TB ~3,4ms),
FBX 247 / 1,2–1,3s (TB ~5ms), MAT 337 / ~0,5s, còn lại <0,3s mỗi loại;
ngoại lệ là 2 GIF (~0,8s/file) và 2 FAB (~0,3–0,6s/file) bị convert lại
mỗi lần mở. Audio warm không đáng kể (OGG/WAV tổng <0,2s/mỗi lần mở);
scene/prefab/UI import cũng ~0. Tức: warm chậm vì **số lượng file ×
chi phí cố định nhỏ cộng với vài file ngoại lệ đắt**, cold chậm vì
**convert thật từng file**, chủ yếu FBX và PNG texture.

**Bẫy tiến độ 52%:** thanh tiến độ của `LoadProject` chia ba băng bằng
helper map `(0,k.Q)(cb,scale,offset)`: llf chiếm 0–50% (ve() nửa đầu,
loop nửa sau), `importFolder(Assets)` 50–75%, settings 75–99%. 52%
=tức ~8% số file của importFolder — nhưng mẫu số là **số file**
(`GetTotalFileCount` bằng Dirent), còn tử số chỉ tăng sau khi từng
`importSingle` hoàn tất, nên các cụm file đắt (FBX lúc cold, GIF/FAB
lúc warm) làm băng đứng yên hàng chục giây trong khi các thư mục file
nhẹ thì trôi nhanh. Nhãn filename cũng không cứu được: ở pha llf nó là
đường dẫn tương đối dài (bị CSS cắt cụt), ở pha importFolder callback
lại truyền `filename=e` — biến thư mục cha, không phải file đang xử
lý. Ở phía Run/build, các pha dài (compile trong exportFCG, atlas,
đóng zip) không phát progress theo thời gian thực nên thanh đứng ở
mốc pha trước đó (thường là 0%) — đúng quan sát "kẹt 0% rất lâu".
Cancel chỉ được kiểm tra giữa các pha nên nút X trông chết trong lúc
một pha dài đang chạy.

## Chốt cho 12.1+

- Probe v2 cho đường load phía client (debugview: entry → loadFiles →
  scene ready) trước mọi tối ưu gameview.
- Đánh giá lại giá trị của bốn trial song song hoá `loadData` sau probe v2:
  nếu chúng chỉ tác động BUS preview thì giữ trial cho đúng phạm vi đó,
  không tính vào ngân sách Run.
- Mục tiêu đo tiếp theo: tách `visit` và `atlas` warm (2–10s biến thiên)
  theo tập file dirty; finalExport ~2,6s ổn định là ứng viên nén sau.
