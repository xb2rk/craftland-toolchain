# Phase 12 Audit — các patch tối ưu hiện có còn cải thiện được gì, và các đường chưa chạm vào

Ngày: 2026-12-30. Phạm vi: các spec production liên quan load/run/save
(`io-load-yields`, `io-purge-fast`, `ui-saveproject-chunking`,
`ui-build-phase-yields`, runtime `cache-uptodate`, `compile-dedupe`) và
các đường chưa có patch nào bảo vệ (cold convert, atlas/visit, debugview
load trùng, progress/cancel). Số đo nền ở `docs/PHASE12-BASELINE.md`,
registry hàm ở `docs/PHASE12-HOTSPOTS.md`.

## Audit từng patch hiện có

### `io-load-yields` (production) — còn dư địa nhỏ, không phải nút thắt chính

- Cơ chế: memo StatSync theo path (30s, trong RAM) + memo kết quả md5
  theo `path|size|mtimeMs|metaJSON` trong fingerprint module `74310`;
  `GetTotalFileCount` bằng Dirent; throttle progress callback 50ms.
- Hạn chế đã thấy: cả hai memo đều **chết theo tiến trình** — mỗi lần mở
  editor mới lại stat + md5 lại toàn bộ `ve()` prepare (0,6–2,6s). Persist
  memo xuống đĩa (kèm key size+mtime+meta như hiện tại) là cải thiện được,
  nhưng trần lợi ích chỉ ~2s/lần mở — ưu tiên thấp.
- Throttle 50ms tự nó vô hại, nhưng cộng với việc progress chỉ tăng sau
  từng `importSingle` xong thì cảm giác đứng hình ở các cụm file đắt là do
  cơ chế gốc, không phải throttle.

### `io-purge-fast` (production) — đã tốt, không còn gì nhiều

- Một Dirent walk dựng map path→isDirectory, tái dùng qua depth counter,
  rebuild khi cũ hơn 5s, lỗi thì fallback stock vĩnh viễn (sticky flag).
- Lưu ý vận hành: map key là đường dẫn join từ `projectFolder` — trên
  Windows phân biệt hoa thường của path từ `GetFullPath` phải khớp với
  Dirent walk, nếu không sẽ miss và fallback `removeGFileAndChildren`
  (hành vi stock). Không có bằng chứng việc này đang xảy ra; giữ nguyên.

### `cache-uptodate` runtime (production) — đúng hướng nhưng phạm vi hẹp

- Fast-path mtime cho `CheckCacheUpToDate`: source cũ hơn `.info`
  snapshot + mọi output còn tồn tại ⇒ coi là up-to-date, adopt `infoMd5`.
  Chỉ các importer có gọi `CheckCacheUpToDate` (audio/texture/terrain
  theo thiết kế module) mới hưởng lợi.
- Khoảng trống: các handler gif/fab có vẻ không đi qua đường này (hoặc
  đi qua mà snapshot không khớp) — đây là một trong hai giả thuyết cho
  việc chúng convert lại mỗi lần mở. Probe v5 (`import-decide:*`) sẽ trả
  lời phía fingerprint; phía `CheckCacheUpToDate` của gif/fab cần đọc
  handler trong `common~E` ở lượt đào sâu tiếp theo.

### Các đường chưa có patch bảo vệ nào

1. **`_importSingle` convert khi fingerprint miss** — toàn bộ chi phí
   cold (FBX 725s, PNG 225s trên Steal-An-Egg) và phần warm đắt nhất
   (gif/fab re-convert). Mutex `_importSingleMutex` khoá toàn cục kể cả
   phần convert stateless. Đây là mục tiêu tối ưu số một cho cả cold
   lẫn warm.
2. **Debugview load lại toàn bộ project mỗi Run** — cùng một
   `loadProject` dùng chung chạy lại trong cửa sổ debug (7,4–12,5s).
   Chưa rõ có đường snapshot/IPC nào của stock để tái dùng cây GFile của
   editor hay không; cần đọc đường `bus-loadproject` trước khi đề xuất.
3. **Atlas rebuild theo trạng thái cache** — `loadAtlasesFromCache` loại
   sprite nào `md5Info != meta.__infoMd5` rồi `SetDirty` → rebuild ở
   build (`span:atlas` 0,7–26,5s). Nếu gif/fab không có `__infoMd5` ổn
   định thì atlas dirty theo chuỗi — cùng một gốc rễ với mục 1.
4. **Progress/cancel** — thanh % theo số file (đứng ở 52% lúc cụm FBX),
   filename ở importFolder là thư mục cha, cancel chỉ kiểm tra giữa các
   pha. Sửa biểu diễn tiến độ là thắng nhanh về cảm nhận; cancel xuyên
   pha/tiến trình con là thay đổi hành vi cần thiết kế riêng.

## Cổ máy fingerprint — vì sao gif/fab trượt (giả thuyết cần probe v5 kiểm chứng)

`_importSingle` có hai cửa thoát nhanh: (a) GFile đã có theo path và
không `update` → return ngay; (b) `preparedImports` từ `ve()` khớp
fingerprint `(0,fe.v)(e,meta)` → handler nhận `t.result` và bỏ qua
convert. Cửa (a) hiếm khi trúng ở llf vì cây GFile đang được chính vòng
llf dựng lên; nên mọi thứ đi qua cửa (b). Nếu meta của file bị ghi lại
trong lúc import (nhánh duplicate-guid: `s.fileId=t, s.Save(e)`), meta
đổi → fingerprint lần mở sau không khớp bản `ve()` đã chuẩn bị → convert
lại → ghi meta lại → vòng lặp vô hạn qua các lần mở. GIF/FAB là hai loại
duy nhất còn convert lại warm (FBX/PNG/MAT đều khớp), nên giả thuyết này
đang là ứng viên chính. Probe v5 đếm `early-hit / fp-hit / fp-miss /
no-prepared` theo đuôi file trên một lần mở warm sẽ phân định.

## Kết quả probe v6/v7 (đã đo, không còn là giả thuyết)

Mở warm PVZ với probe v6/v7 cho thấy gif/fab/mat/particles đều là
`noprep-nodesc-newid-md5absent`: descriptor của chúng không đăng ký
`onPrepareImport` (khác texture `I.kS`, sound `G.Zv`, FBX `D.T9` đều có),
và meta tại thời điểm import không mang `__infoMd5` — handler GIF có đặt
`__infoMd5` trong nhánh readOnly/convert nhưng không được persist ổn
định vào `.meta`. Hệ quả: `ve()` bỏ qua các loại này, `_importSingle`
không có prepared result, handler convert từ đầu mỗi lần mở. Vá tại seam
bằng cách so fingerprint với `__infoMd5` **không khả thi** vì field này
vắng. Điểm vá đúng là tại chính handler:

- **FAB (đã làm trial `io-fab-cache-skip`):** handler `T` luôn đọc toàn
  bộ file `.fab` qua JSZip (`A()`) trước khi `w()` hỏi
  `CheckCacheUpToDate`. Trial đặt chính phép kiểm tra đó lên trước
  `A()`+`w()`: cache tươi + đã có manifest trong meta + thư mục Cache
  tồn tại thì bỏ qua cả hai, đi thẳng tới đoạn dựng GFile từ manifest.
  Nghi ngờ bất kỳ điểm nào cũng rơi về stock.
- **GIF (chưa làm):** handler `z` có nhánh rẻ khi `readOnly` (dùng cache
  `Cache/Gif/<fileId>/source.gif`) nhưng nhánh đó đánh mất
  `spriteNames` của atlas khi chưa có GFile cũ — cần đọc kỹ đường đồng
  bộ atlas `F()` trước khi vá, tránh làm hỏng sprite list.

## `ve()` prepare — fingerprint rẻ, công việc chuẩn bị mới đắt

Số liệu lượt mở warm sau khi cài trial concurrency (PVZ 17:23 và DigAPet
17:39 local) làm rõ chi phí không nằm ở hàm fingerprint: `fe.v` chỉ md5
của chuỗi `metaJSON,size,mtimeMs` (đã được `io-load-yields` memo hoá
trong tiến trình). Phần đắt là `desc.onPrepareImport` cho từng file ứng
viên trong `ve()` (kiểm tra cache/convert trước, chạy `Math.min(ye=4)`
worker): PVZ warm chuẩn bị 0,6–2,6s, DigAPet có lượt 32,9s khi cache
lạnh/churn, lượt warm sau đó 1,1s. Tức prepare đắt khi phải convert
thật hoặc kiểm cache sâu trên nhiều file, không phải do md5.

Hướng tối ưu xếp theo độ chắc:

1. **Nâng workerConcurrency (trial `io-ve-concurrency`, 4→12):** nếu
   prepare là convert/check IO-bound thì thắng tuyến tính theo worker;
   cần thí nghiệm cold-prepare đối chứng (đổi tên thư mục `Cache` của
   project rồi mở lại) mới quy được công.
2. **Persist memo fingerprint/prepare xuống đĩa** (`Temp/ProjectCache`,
   cạnh `filecahce.json` hiện có): key `path|size|mtime|metaJSON` đã đủ
   tự vô hiệu khi file đổi; lúc mở sau chỉ cần stat để khớp key thay vì
   chạy lại prepare cho file không đổi. Trần lợi ích ~vài giây/lần mở
   (phần prepare), ít rủi ro hơn hai phương án dưới.
3. **Restore cây GFile từ snapshot đĩa:** `loadCache` hiện chỉ khôi phục
   danh sách `projectFiles`, không khôi phục cây — nên llf loop phải
   `importSingle` lại từng file và `ve()` chuẩn bị lại từ đầu. Nếu cây
   được persist kèm fingerprint từng file, `ve()` bỏ qua được ứng viên
   nào `FindGFile(fileId)` đã có (điều kiện sẵn có trong `ve`) và llf
   early-hit hàng loạt. Thắng lớn nhất nhưng rủi ro nhất (stale tree
   phải vô hiệu theo fingerprint từng file).

## Thí nghiệm cold-prepare (DigAPet, xoá Cache, 12 worker)

Đổi tên `DigAPet/Cache` (576MB) sang `Cache.bak` rồi mở lại project với
trial `io-ve-concurrency` đang cài: `llf-prepared` = **100.845ms** trong
tổng LoadProject 129,4s — tức prepare lạnh chiếm ~78% thời gian mở.
Con số này **không** chứng minh 12 worker tốt hơn 4: baseline 32,9s trước
đây đo ở trạng thái cache churn một phần và không có cửa sổ PVZ mở song
song tranh chấp CPU như lần này (PVZ load 10:48:41–10:49:02 chồng lên
giữa prepare). Kết luận chặt: (1) fingerprint `fe.v` tự nó rẻ — phần đắt
là `onPrepareImport` của từng descriptor (texture/FBX/sound) khi cache
lạnh, và công việc đó không tự động song song hoá tuyến tính theo worker;
(2) trial concurrency **chưa promote** — cần A/B cùng trạng thái lạnh
(đổi tên Cache, mở một mình, không mở project khác song song) mới kết
luận được; (3) hướng persist verdict prepare xuống đĩa vẫn là ứng viên
chính cho cold lẫn warm, vì nó cắt hẳn công việc lặp lại thay vì tranh
CPU cho chúng.

Quyết định tạm thời: giữ `io-ve-concurrency` ở trạng thái trial, không
đưa vào production selection cho tới khi có A/B lạnh sạch.

## Trial snapshot thất bại lần đầu (2026-12-30, đã retired)

`io-load-snapshot` (khôi phục cây GFile từ snapshot đĩa) gãy ngay lần
chạy thật đầu tiên trên PVZ: publish kết thúc bằng `span:exportFCG`
error sau 41,6s và editor ngập lỗi quanh các GFile được khôi phục.
Nguyên nhân cấu trúc, không phải lỗi đánh máy: GFile được dựng bằng
constructor trần (`new l.o(id,type,path,meta)`) thiếu các bất biến mà
đường import thường bảo đảm — `content` chưa nạp, `treeViewData`
chưa dựng, và việc `importFolder` AddChild + bắn CREATE event trên
các file đã khôi phục tạo trùng lặp. Ngoài ra hai cửa sổ editor mở
song song đua nhau ghi snapshot. Trial đã chuyển trạng thái
`retired` kèm lý do; production khôi phục ngay trong ngày. File
`Temp/ProjectCache/gfile-snapshot.json` còn lại trong project bị
production bỏ qua hoàn toàn. Muốn theo hướng này phải dựng lại
GFile qua đúng đường construction của `_importSingle` (kèm onInit/
content/treeViewData) và chỉ khôi phục khi một cửa sổ duy nhất mở
project — chi phí/rủi ro cao hơn persist memo prepare (P4), nên
thứ tự ưu tiên đổi lại: persist memo trước, snapshot sau.

### Hồi v2/v3.2: promote rồi revert trong ngày

Bản v2 (đăng ký thuần + `onInit` + lưu/khôi phục `info`, không tự nối
cha) sửa được lỗi publish của v1 và tự chữa được `info` rỗng của gif
(v3.2): load ấm PVZ xuống 10,1s, không còn `pac sprite error`, Run/
exportFCG vẫn ok — nên đã promote (`fff0586`). Ngay sau đó người dùng
phát hiện vật thể trong scene (cây/cỏ) **mất visual** ở các lần mở
khôi phục bằng snapshot: GFile khôi phục chỉ có identity + info, bỏ
qua đường `_importSingle` dựng và nạp content thật (mesh/prefab +
đăng ký cache server) mà bundle cho gameview được dựng từ đó; client
chỉ render những gì bundle có nên vật thể vô hình. Đây là lỗi đúng/
sai phía editor JS, không liên quan wasm. Đã revert cùng ngày: gỡ
selection hai phía, khôi phục pin parity `8c00c96e…`, build production
sạch cho đúng hash trước promote (`b70403ca…`, asar test 64/64). Kết
luận: hướng khôi phục cây GFile bị bỏ hẳn — muốn đúng phải đi qua
đúng đường construction + content của `_importSingle`, tức là làm lại
import. Phần thắng ấm còn giữ được là persist memo prepare
(`io-prepare-persist`, production).

## Độ ưu tiên đề xuất cho các increment tiếp theo

| Ưu tiên | Việc | Lợi ích kỳ vọng | Rủi ro |
| --- | --- | --- | --- |
| P0 | Chạy probe v5 trên một lần mở warm (PVZ) để chốt giả thuyết fingerprint | Quyết định đúng điểm sửa | Không (chỉ đo) |
| P1 | Sửa điểm trượt fingerprint của gif/fab (tạo meta một lần ổn định, hoặc tính fingerprint sau lần Save cuối) | Warm mở nhanh hơn vài giây; atlas bớt dirty | Trung bình — động chạm meta/fileId, cần kiểm chứng fileId ổn định qua hai lần mở liên tiếp |
| P2 | Tách pha convert khỏi mutex (convert song song có giới hạn → đăng ký GFile tuần tự trong khoá) cho FBX/PNG cold | Cold 11 phút → kỳ vọng vài phút trên máy nhiều lõi | Cao hơn — race trên cây GFile, thứ tự lỗi liêng quan; cần thí nghiệm cold trên bản copy + so sánh output convert |
| P3 | Sửa tiến độ/cancel (filename thật, % theo chi phí/pha, cancel xuyên pha dài khi khả thi) | Cảm nhận tiến độ đúng bản chất | Thấp |
| P4 | Persist memo fingerprint/stat xuống đĩa (kèm key size+mtime+meta) | ~1–2s mỗi lần mở editor mới | Thấp — key đã gồm mtime+size+meta nên stale tự vô hiệu |
| P5 | Điều tra tái dùng load giữa editor/debugview | Tới -7..12s mỗi Run | Cao — thay đổi kiến trúc luồng load, cần đọc đường IPC trước |
