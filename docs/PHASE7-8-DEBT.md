# Sổ nợ Phase 7–8 — các mẫu vá tạm và giải pháp chung đề xuất

Lập 2026-12-29 (cuối phiên Phase 8 census). Các commit Phase 8 đã land là
**vá đúng ngữ nghĩa V1/stock tại từng điểm chạm** (fixture đỏ theo rule ID,
census giảm thật: PVZ 8742→230, fish-it 19719→314 diag ở stage check).
Bảy mẫu dưới đây là chỗ cùng một quy luật bị cài ở nhiều điểm chạm — nợ là
*trùng lặp cơ chế*, không phải sai ngữ nghĩa. Mỗi mẫu có một giải pháp chung
đề xuất; xử lý theo thứ tự ưu tiên, mỗi mẫu một increment có fixture + census
harness (`TestRealProjectCompile`) làm cổng hồi quy.

## Mẫu A — Component identity xuyên tier (editor/builtin/project)

- Triệu chứng đã vá: `fieldOf` union cross-origin, `componentBases` mọi
  origin, `sameComponent` (kind+name) trong `entityViewAssignable`, root
  `entity<Entity>` so tên. Stock/V1 coi component là một identity theo tên
  (`Alloc.Types[name]`, `BS.ComponentBases[name]` toàn cục); candidate tách
  theo origin+module nên phải union ở từng điểm chạm.
- Giải pháp chung: **một component index theo tên xuyên origin trong
  Registry** (`componentEntries` đã là mầm). Mở rộng: mọi lookup component
  (field, bases, platform, derived parts) đi qua index này; `sameComponent`
  là phép so sánh identity chuẩn duy nhất. Dài hạn: Build hợp nhất
  editor-partial + builtin-main thành một symbol space cho component.
- Chủ sở hữu: `internal/sema/registry*.go`.

## Mẫu B — Split declarations (abstract/partial)

- Đã vá: Build merge canonical + union fields/decorators (Player ×12 file,
  AnimationControllerAttachable abstract+partial).
- Giải pháp chung: cơ chế đã generic trong `Build`/`mergeSplitDecl`; nợ còn
  lại là merge chỉ trong một origin — khi Mẫu A xong, merge chạy trên index
  xuyên tier. Kiểm tra thêm: enum split không gắn `partial` có tồn tại trong
  stock không (ItemIDType PVZ — xem nợ mở dưới).

## Mẫu C — Editor-generated symbols từ hai nguồn (snapshot JSON vs .fcc)

- Triệu chứng đã vá: enum members (snapshot trước, decl sau qua
  `enumDeclAttempts`), declare-graph props (`GraphFieldType` đọc
  `DeclarePropDecl`), editor graph field IDs (`ResolveEditorGraphField`
  chỉ có ID, không type).
- Giải pháp chung: **một phép join editor do toolchain sở hữu** — snapshot
  × decl theo symbol site, phát ra editor symbols đã resolve (kiểu + wire
  ID) lúc load `Generation`; sema chỉ tiêu thụ handles đã join, bỏ mọi
  fallback snapshot/decl rải rác trong checker/registry.
- Chủ sở hữu: `internal/toolchain` (join) → `internal/sema` (consume).

## Mẫu D — Entity-view assignability bị tách ba đường

- Đã vá: nhánh entity trong `Assignable` (bare/root/combine), cast rule
  `cast-entity` riêng, `callArgumentAssignable` riêng.
- Giải pháp chung: một hàm `entityViewAssignable` dùng chung cho
  assign/call/cast (tham số: mode plain/compound, container flag), thay vì
  mỗi đường tự diễn giải root/combine/nil.

## Mẫu E — Graph references qua alias (nhiều cửa vào)

- Đã vá: `resolveGraphTypeArg` (entity<Graph> qua alias), `GraphFieldType`
  (decl + declare), checker `graphFieldType` on-demand inference,
  `ResolveGraphImport` cho calls, `ResolveEditorGraphField` cho editor.
- Giải pháp chung: **một GraphResolver trong Registry**: alias → target →
  member (field đã khai báo / field suy từ initializer / declare prop /
  func), checker không còn tự mở decl. On-demand inference hiện nằm trong
  checker; khi gom, inference thuộc resolver với memo dùng chung.

## Mẫu F — Ma trận tương thích bị tách (assign/call/cast/field-init)

- Đã vá rời rạc: object nhận mọi loại + nil (assign), nil→object (call),
  erased List/Map (call), enum→element define (assign), nil→collection/
  entity (NilAssignable, Phase 7), graph-field write (đường riêng với
  compound rules).
- Giải pháp chung: **một hàm tương thích duy nhất parameterized theo
  context** (plain/compound × container × value-form), mọi điểm ghi
  (assign, call arg, tuple field, graph field, return) gọi chung; khác biệt
  context là tham số tường minh thay vì bản copy.

## Mẫu G — Async context và named-type attempts (bảng thứ tự)

- Đã vá: listener async=true (V1 bindFunctionBody), `namedTypeAttempts`
  thêm tuple builtin/editor, `enumDeclAttempts` tách bảng riêng.
- Giải pháp chung: hai bảng này là một ma trận origin×kind với cột prelude;
  gom thành **một bảng attempts sinh từ ma trận** (mỗi row: WHY + nguồn V1)
  dùng cho cả type và enum resolution. AsyncContext nên là state của checker
  đặt từ một bảng decl-kind → async (listener/func/anon) thay vì rải ở từng
  check*Decl.

## Nợ mở (chưa vá, chờ phiên generic từng mẫu)

Census cuối phiên (stage check): PVZ 230 diag/329 file, fish-it 314/525;
4 project còn lại thiếu editorGen snapshot trên đĩa (environment, không
phải gap candidate) nên chưa census sạch được.

- PVZ: enum `ItemIDType` không member nào resolve (DataParser map literal —
  nghi enum split/partial ở builtin Items.fcc hoặc member decode fail);
  tuple plan còn ở DailyLoginRewardData; indexed compound update
  (PlayerSessionStats); unresolved `cursor`/`typeBitCount` (out-var/for-range
  locals trong Storage codec); binary operands rải rác còn lại.
- fish-it: các cụm nhỏ còn lại sau 314 (graph field write/cannot assign
  phần còn sót, cast rejected, CreateData/SyncProtocol call_none).
- Field-diff vs stock trên bundle thật: **chưa làm được** vì cả hai project
  còn dừng ở stage check — điều kiện tiên quyết là census về 0 trên ít nhất
  một project nhỏ. Switch harvest, bench, CI restore, dọn vật lý (.agents)
  thuộc Phase 8 còn treo, không nằm trong sổ nợ ngữ nghĩa này.
