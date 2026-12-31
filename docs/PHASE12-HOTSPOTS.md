# Phase 12 Hotspots — các hàm nặng đã đo, chạy lúc nào, mốc probe nào

Registry để debug/roadmap tra cứu nhanh. Mọi con số từ phiên đo thật
15:36–16:43 ngày 2026-12-30 (PVZ + Steal-An-Egg), xem `docs/PHASE12-BASELINE.md`.
Probe: `trial-lifecycle-timing` → `%TEMP%/fc12-lifecycle.jsonl`, join bằng
`scripts/p12-join-lifecycle.py`. Leaf là của stock `1.20.4830487`
(`217919f5…`); tên leaf thay đổi theo baseline, tên hàm/method thì ổn định.

## Bảng các hàm nặng theo thời điểm kích hoạt

### Mở project lần đầu / cold (chưa có Temp hoặc cache convert)

| Hàm | Nơi ở (stock) | Cơ chế chậm | Số đo | Probe |
| --- | --- | --- | --- | --- |
| `importFolder` → `importSingle` → `_importSingle` (nhánh FBX) | `common~ED` (host) + `common~E` (handler `W(...)` gọi `ImportFBX.exe`) | Convert từng FBX bằng tiến trình con riêng lẻ (~0,85s/file), tuần tự hoá bởi `_importSingleMutex`; đĩa ~0MB/s vì nghẽn spawn/CPU một lõi | Cold Steal-An-Egg: 286 FBX/259s lần 1, +153 FBX lần 2 nối tiếp; ngoại suy ~11 phút cho 797 FBX | `importSingle-slow` (chỉ log >30ms, kèm wait mutex + tên file) |
| `importSingle` (nhánh gif/fab) | như trên | Convert sprite gif prefab (~0,55s/file) và fab (0,2–9,6s/file) cũng tuần tự qua cùng mutex | Warm: gif median 550ms ×66 = 34,4s/phiên; `BallHit.fab` 9,1s + 9,6s ở hai lần mở (không bao giờ ổn định) | `importSingle-slow` theo đuôi file |
| `ve()` fingerprint-prepare (`preparedImports`) | module fingerprint `74310` (xem spec `io-load-yields`) | Stat + md5 từng file trong `projectFiles`; đã được memo hoá 30s bởi `io-load-yields` | 0,6–1,9s khi warm; cold không có Temp thì bỏ qua (projectFiles rỗng) | `llf-prepared` |
| `loadPackage` event + official libraries | `common~ED` `loadProject`: vòng đọc `official_package.csv` rồi `loadLibrary` từng gói | Tuần tự từng library, có `CopyFileSync` cho gói force-import | loadPackage-fire 1,1–3,4s; official-done thêm 0,3–1,4s | `lp-loadpackage-fire`, `lp-official-done` |

### Mỗi lần mở project (kể cả warm)

| Hàm | Nơi ở | Cơ chế chậm | Số đo | Probe |
| --- | --- | --- | --- | --- |
| `loadLastExistingFiles` vòng lặp chính | `common~ED` host `loadProject` | Với mỗi file trong `projectFiles`: Exists+Stat, `_.X.Create` (ghi meta nếu thiếu fileId), rồi `await importSingle` **tuần tự**. File nào fileId lệch là bị gán lại + ghi meta mỗi lần mở | Editor: 6,8–8,5s (Steal), ~6,8–14s (PVZ các lần mở chồng lấn); debugview: 3,6–6,1s | `lp-lastfiles-done` trừ `lp-libraries-done`; `llf-done` trừ `llf-prepared` |
| `importFolder` (assets/settings) | `common~ED` | Đệ quy toàn cây Assets, `importSingle` từng file chưa có GFile; ở lần mở 2 của Steal nó gánh phần import mà llf bỏ qua | 1,0–2,2s warm; lần 2 Steal ~29,5s (gánh tập gif/fab chưa ổn định) | `lp-assets-imported` − `lp-lastfiles-done` |
| `purgeDeletedFiles` | `common~ED` | Đã tối ưu hoá bởi `io-purge-fast` (một Dirent walk thay vì probe từng node) — giữ làm mẫu đối chứng | Không còn trong top chi phí | (không probe; regression check khi nghi ngờ) |

### Mỗi lần Run / build (`_OnBuild`, mọi span qua `WrapSpan`/`WrapTransaction`)

| Hàm/pha | Nơi ở | Cơ chế chậm | Số đo warm (median PVZ) | Probe |
| --- | --- | --- | --- | --- |
| `resourceExport` → `visit` | `common~.` orchestrator (`m("visit", …)`) | Duyệt/toàn bộ resource để collect; lạnh lần đầu nạp lazy nhiều | Lạnh 13,5s → ấm ~2,3s | `span:visit` (lấy lần đầu trong run) |
| `resourceExport` → `atlas` | như trên | Dựng atlas theo trạng thái cache/tập dirty — biến thiên lớn nhất giữa các run | 0,7–9,7s; đỉnh 26,5s sau churn cache | `span:atlas` |
| `resourceExport` → `strategy` | như trên | Chiến lược đóng gói tài nguyên | ~1,5s ổn định | `span:strategy` |
| `finalExport` | `common~.` | Đóng gói cuối (gồm nén zip phía editor) | ~2,6s (2,5–4,9s) | `span:finalExport` |
| `exportFCG` → `CompileInternal` | `common~.` + editorview host | Xoá editorGen+compiledOutput, `GenerateEditorLib`, spawn compiler (wrapper hoặc stock khi build/publish); compiler ta ấm chỉ vài trăm ms, miss ~1–1,7s | span:exportFCG median ~2,0s; span:compile 0,4–1,7s | `span:exportFCG`, `span:compile`, telemetry `cache=` |
| `uploadGSResource` + `applyForServer` | `common~.` | Upload/áp dụng tài nguyên lên server local của editor | ~0,7s + ~2,0s | hai span tương ứng |
| `RunGame` → `openGameWindow` | `common~.` | Tạo cửa sổ game + nạp entry | ~1,1s ổn định | `rungame-start`, `rungame-window`, gameview `entry-init` |
| Debugview `LoadProject` (mỗi Run mở debug window) | `js/debugView` class `ci` → cùng host `loadProject` ở `common~ED` | Chạy lại toàn bộ ruột mở project trong cửa sổ debug: loadPackage + llf + importFolder | 7,4–12,5s mỗi Run; `loadFiles` chỉ ~3ms trong đó | `debug-loadproject-start/end`, các mốc `lp-*` mang href debugView |

### Mỗi lần save / autosave

| Hàm | Nơi ở | Cơ chế chậm | Số đo | Probe |
| --- | --- | --- | --- | --- |
| `SaveProject` + listeners `OnEvtProjectBeforeSave` | `common~ED` host `SaveProject`; listener compile ở editorview `Init` | Fire-and-forget `Compile(!1,!0)` → build nền contextless→`editor` (đã có smart guard `ui-save-compile-guard` cắt khi không dirty script) | Autosave nền ~10 phút/lần lúc chưa guard; sau guard: lưu UI không spawn editor (đã xác nhận một phía) | dedupe spawn `purpose=editor` vắng/mặt; console `[fc-guard]` |
| `GenerateEditorLib` khi save/import | editorview host | Regen toàn bộ header+symbol rồi ghi 5 file; import còn kích hoạt storm (78 lần/14s khi import asset, 11.3) | Ấm 20–90ms/lần; đuôi ghi file 65–92ms | (trial-editorgen-timing) + dedupe `GenerateEditorLib took` |

### Các hàm đã đo và vô tội (đừng tối ưu mù)

`loadFiles` ~3ms; tuple `OnProjectLoaded` ~0,2ms; `lp-after-cache`/
`lp-cache-server` ~15ms; `exportMainScene`/`modExport`/`exportUI`/
`locExport`/`mergeGamedata`/`packScene` đều <100ms; `meshCombine`
0,2–0,35s. `GenerateHeaderFile` 16 generator cộng lại vài ms (11.2).

## "Chạy lần đầu" xảy ra ở đâu — cheat sheet

| Lần đầu | Hàm phải trả giá lạnh | Chi phí đã đo |
| --- | --- | --- |
| Mở project sau khi xoá Temp/Cache | `importSingle` nhánh FBX/gif/fab (convert + tạo meta) | ~0,85s/FBX × 797 ≈ 11 phút (Steal-An-Egg, ngoại suy); file đã convert giữ lại nên giết giữa chừng không mất phần đã xong |
| Run đầu tiên sau khi mở editor | `visit` + `atlas` (lazy load resource/settings) | visit 13,5s→2,3s; atlas 9,3s→biến thiên |
| Regen đầu tiên sau nạp module | `GenerateEnumsSymbol` (lazy resource settings) | 232–453ms rồi ~3ms |
| Spawn compiler đầu sau khi slot đổi binary | L3 key đổi theo `exeContent` (by design) | miss một lần rồi hit |
| Mở debug window mỗi Run | Toàn bộ `loadProject` chạy lại trong cửa sổ debug | 7,4–12,5s |

## Tổng theo loại file (đo bằng import-agg của probe v4)

Cold (Steal-An-Egg, xoá Temp/Cache, một lần nhập trọn ~990s import):
FBX 797 file/725,5s (TB 910ms, gồm LOD0–3) · PNG 640/225,3s (TB 352ms) ·
GIF 19/20,2s · JPG 4,6s · MP3 4,1s · FAB 17/3,1s.
Warm mỗi lần mở (PVZ, pha llf): PNG 782/2,4–3,0s · FBX 247/1,2s ·
MAT 337/0,5s · GIF 2/1,4–1,8s · FAB 2/0,6–1,2s · còn lại (fcg/prefab/
ui/scene/audio) <0,3s mỗi loại. Kết luận: warm chậm vì số lượng × chi
phí nhỏ + vài file ngoại lệ (gif/fab) bị convert lại; cold chậm vì
convert thật, FBX và PNG texture chiếm ~96%.

## Bẫy tiến độ (giải thích các mốc đứng yên người dùng thấy)

Thanh % của LoadProject chia băng: llf 0–50% → importFolder(Assets)
50–75% → settings 75–99% (helper `(0,k.Q)(cb,scale,offset)`).
Mẫu số là số file, tử số chỉ tăng **sau** khi từng `importSingle`
xong — cụm file đắt (FBX cold, GIF/FAB warm) làm thanh đứng ở 52%
hàng chục giây. Filename ở pha importFolder lại là thư mục cha
(`filename=e`), và ở pha llf là đường dẫn dài bị cắt cụt. Phía Run:
các pha dài (compile, atlas, đóng zip) không phát progress theo thời
gian thực nên thanh đứng ở mốc đầu pha (thường 0%).

## Cancel mù (UX bug đã ghi nhận)

Cancel của Build service chỉ được kiểm tra giữa các pha `_OnBuild`
(`isCanceled` + yield giữa pha từ `ui-build-phase-yields`). Một pha dài
(stock compile 26–27s tường ở Steal-An-Egg khi export, atlas tới 26,5s,
đóng zip ở main process) không dừng được bằng nút X; `StopRunGame` chỉ
giết client. Tiến độ 0% câm trong các pha dài là hệ quả của việc
progress chỉ cập nhật theo pha. Ứng viên 12.x: truyền cancel xuống
tiến trình con/pha đang chạy và hiển thị tiến độ theo span thật.
