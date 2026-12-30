# Phase 11.4 Identity — quyết định hybrid: app.asar ổn định ID, compiler canonical hoá phần không tiêu thụ

Ngày: 2026-12-30. Câu hỏi: `EditorGenSymbol.json` churn mỗi regen (11.3);
identity/L3 của compiler phải theo cái gì để (a) không bust vì random vô
nghĩa, (b) không bao giờ hit sai khi semantics đổi thật.

## Quyết định

**Hybrid, chia theo chủ sở hữu của từng nguồn biến thiên** — không chọn một
đường duy nhất:

| Nguồn biến thiên | Chủ sở hữu quyết định | Cơ chế |
| --- | --- | --- |
| Res graph registration suffix (`EDITOR_GEN_RESOURCE_REGISTERATION_ID<random>`, đổi mỗi lần module JS nạp) | **Compiler canonicalize** | `EditorSnapshot.SemanticDigest()` chuẩn hoá hậu tố về tiền tố trần; `Generation.SemanticDigest` dùng nó thay strict digest, `RawDigest` giữ strict để audit |
| ERes* enum declaration IDs (static âm / graph-map dương, random mỗi lần sinh) | **app.asar stabilize** | spec `editorgen-stable-ids` (giữ nguyên cơ chế hash-derived hiện có) — compiler giữ strict vì đây là ID thật vào wire |
| Producer completeness: tập item của `EResPrefab` (223→145 trong storm import), giá trị item UI enums (blank/0 → thật lúc 11:14) | **Không ai canonicalize — strict là đúng** | đây là semantics thật của symbol tại thời điểm regen; L3 miss là hành vi đúng, tối ưu nằm ở giảm regen thừa (11.6/Phase 12), không phải nuốt khác biệt |
| Bail-out của stable-ids (producer vắng mặt / trùng tên / probe cạn) | **app.asar quan sát được + compiler strict** | spec nay `console.warn('[FCC EditorGen] stable-ids bailout: …')` ở cả ba điểm bail; khi bail, ID random giữ nguyên và identity bust — miss an toàn thay vì hit sai thầm lặng |

## Bằng chứng an toàn cho từng phía

> **Erratum (2026-12-30, lỗi kick lần đầu của PVZ):** khẳng định dưới đây
> sai. Compiler **có** tiêu thụ registration ID của snapshot qua đường
> stamp của lower vào IR payload (`emit/editorGraphFieldIDs`,
> `emit/assign.go`): output đã compile nhúng suffix của Res 218 chỗ trên
> PVZ, trong khi semantic digest chuẩn hoá nó đi. L3 hit xuyên editor
> session vì thế trả bundle mang suffix cũ → match kick ngay. Vá (cùng
> ngày): L3 key mang thêm generation token + suffix Res (`edsuffix:`),
> semantic digest giữ nguyên cho identity/dedupe. Phần còn lại của mục
> này giữ nguyên như bằng chứng lịch sử.
>
> **Live-verified 2026-12-30:** sau khi cài slot build mới, compile đầu
> của editor session mới là `cache=miss` (~1,4s), preview sau hit 43ms;
> match vào bình thường không cần rename cache (người dùng xác nhận).

**Canonical hoá Res suffix ở compiler là an toàn** vì compiler không tiêu
thụ graph ID của snapshot ở bất kỳ đường output nào: `GraphRegistrationID`
/`GraphFieldID` chỉ có caller là test (grep toàn `compiler/internal`),
graph thật của script đến từ header `.fcc` (byte-identical qua mọi regen,
11.3). Ngược lại, **ERes enum ID có vào wire**: `sema.joinEditorWireIDs`
(`wire_ids.go`) join `KindEnum` editor symbols từ `EditorSnapshot.EnumID`,
nên loại chúng khỏi identity khi app.asar chưa ổn định chúng sẽ tạo L3 hit
trả bundle mang ID cũ — đó là lý do compiler giữ strict và việc ổn định
thuộc về app.asar, nơi gắn được với object producer thật.

**Tự sinh EditorGenLib headless bị bác bỏ** bởi baseline §6 + ma trận 11.3:
phần lớn giá trị đến từ manager/description state trong RAM của editor
(kèm registration settings), không tái tạo được từ đĩa; storm import cho
thấy cùng một project trên đĩa sinh ra 223 rồi 145 item tuỳ trạng thái
registration — thứ mà headless scan không có cách nào biết "đúng" là bao
nhiêu. Pure app.asar stabilize cũng bị bác bỏ một mình: Res suffix là
random phía stock ở module-load, và stable fingerprint của compiler có lỗ
hổng riêng (bên dưới) mà patch phía editor không chạm tới.

## Thay đổi đã land trong đợt này

Compiler (`compiler/internal/toolchain`):

- `EditorSnapshot.SemanticDigest()` — như `Digest()` nhưng graph ID và
  field ID được chuẩn hoá hậu tố registration qua `NormalizeSymbolBytes`
  hiện có. `Digest()` strict giữ nguyên cho `RawDigest`.
- `NewGenerationFull` tách semantic base (canonical snapshot digest)
  khỏi raw base (strict) — trước đây hai nửa dùng chung strict digest nên
  stable fingerprint bị vô hiệu một nửa bởi Res suffix.
- `EditorFingerprintParts`: enum `Items` nay key theo `Value` thay vì
  trường `ID` không tồn tại — trước đây stable projection mù với thay đổi
  giá trị của enum thường (chỉ `ERes*` được cứu bằng nhánh riêng). Golden
  fingerprint re-pin một lần (xem comment tại test).

App.asar (`editorgen-stable-ids`, cả v2 catalog lẫn v1 oracle spec):

- Ba điểm bail-out nay phát `console.warn` có tiền tố
  `[FCC EditorGen] stable-ids bailout:` kèm lý do; không đổi hành vi sinh
  ID. Parity pin old-stock re-pin trong cùng commit theo lệ cũ
  (`7cbca5a0…`).

## Kiểm chứng đã chạy

- Test đỏ→xanh mới trong `toolchain_test.go`: reroll hậu tố registration
  giữ nguyên `SemanticDigest` nhưng đổi `Digest`/`RawDigest`; đổi ERes ID
  hoặc giá trị enum thường vẫn bust `SemanticDigest` (pin an toàn);
  fingerprint phân biệt được thay đổi giá trị enum thường.
- Probe trên toàn bộ snapshot thật `%TEMP%/fc11-symsnaps` (37 bản đọc
  được, gồm hai storm + 11:14): cả strict digest, semantic digest mới và
  stable fingerprint đều phân biệt trọn vẹn 37/37 — canonical hoá không
  làm sập bất kỳ khác biệt producer-state thật nào đã quan sát.
- Strict-build candidate production trên cả hai frozen baselines: 0
  problems (new `68a9dd3a…`, old `7cbca5a0…` khớp pin parity).
- App.asar đang cài trong Studio **chưa** chứa bail-warn (bản `e410b9d2…`
  đang chạy là candidate trước đợt này); cài bản mới để ở đợt restart
  Studio kế tiếp — spec đã sẵn sàng và cổng parity xanh.

## Rủi ro còn lại / việc chuyển sang 11.5

- Telemetry chưa có trường L3 hit/miss tường minh (kết luận 11:14 là suy
  luận từ emitMs) và generation token do `LoadEditorSnapshot` trả ra đang
  bị vứt ở `backend/load.go` — 11.5 cần nối cả hai để identity tranh chấp
  được tra cứu sau sự cố.
- Khi stable-ids bail thật, triệu chứng duy nhất là dòng warn trong editor
  console; chưa có metric đếm được từ ngoài. Chấp nhận ở đợt này, cân nhắc
  đếm qua telemetry ở 11.5.
- Producer completeness (mất item trong storm import) không được "sửa" ở
  tầng identity: nếu storm regen thừa gây L3 miss lặp lại, thuốc đúng là
  coalesce ở tầng gọi (11.6/guard), không phải canonical hoá.
