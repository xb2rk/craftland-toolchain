# Phase 11.5 Pairing Protocol — một thao tác editor truy vết được xuyên editor → dedupe → wrapper

Ngày: 2026-12-30. Trước đợt này, quan hệ app.asar ↔ compiler là một chiều:
app.asar gửi `FCC_BUILD_KIND` (routing thật), `FCC_EDITORGEN_READY=1`
(boolean vô danh), `FCC_TRACE_ID` chỉ khi trial probe cũ cấp (production
không bao giờ có), `FCC_COMPILE_PURPOSE` (chỉ để ghi). Compiler không gửi
lại được gì ngoài stdout/exit code, L3 hit/miss phải suy luận từ `emitMs`,
và dedupe key đổi thì chỉ thấy 12 ký tự đầu của digest mà không biết phần
nào đổi.

## Contract đã chốt (env vào, telemetry ra)

### Editor → compiler (spawn env, qua `compile-dedupe`)

| Biến | Nguồn | Ý nghĩa |
| --- | --- | --- |
| `FCC_BUILD_KIND` | publish-route (`fcMode`) | routing thật (preview/editor/publish/build); giữ nguyên |
| `FCC_COMPILE_PURPOSE` | dedupe suy từ kind, caller thắng | phân biệt Run foreground vs compile nền; giữ nguyên |
| `FCC_TRACE_ID` | caller/publish-route nếu có, ngược lại **dedupe tự mint** `fc-<uuid>` cho mỗi logical call; `-c` không mint (theo publish-route) | khóa join một thao tác xuyên dedupe log ↔ telemetry |
| `FCC_EDITORGEN_DIGEST` | **dedupe tính tại thời điểm spawn**: SHA-256 của `EditorGenSymbol.json` sau chuẩn hoá hậu tố registration (đúng giá trị của key part `genSymbolNorm`), caller thắng nếu đã đặt | thay boolean `FCC_EDITORGEN_READY` làm khóa join phía wrapper; ready vẫn được publish-route gửi cho tương thích stock |
| `FCC_EDITORGEN_READY` | publish-route | giữ nguyên, không còn là bằng chứng duy nhất |

Mọi trường pairing là recording-only: routing, bypass và key derivation
không đổi. Digest được tính lại ngay trước spawn (kể cả sau khi xếp hàng
gặp regen) nên không bao giờ cặp digest cũ với output mới.

### Dedupe log

Dòng spawn/bypass nay kèm `trace=`, `editor=<12 ký tự đầu digest>` và
`parts=exeContent=…,genSymbolNorm=…,fcconfig=…,scripts=<count>@<hash12>`
— đủ để trả lời "key đổi vì phần nào" (trống hổng ghi ở 11.3) mà không cần
log cả digest dài hay stamps thô.

### Compiler → telemetry (`fcwrap-telemetry.jsonl`)

| Trường | Ý nghĩa |
| --- | --- |
| `kind`, `purpose` | như cũ (đã có từ 11.2) |
| `traceId`, `editorDigest` | echo nguyên văn từ env (trống khi caller không gửi) |
| `cache` | `hit` / `miss` / `disabled` — kết quả L3 exact-bundle như một sự kiện ghi lại (`session.Result.CacheHit` → `backend.VerifiedBundle.CacheHit()`), không còn suy luận từ `emitMs` |
| `sources` | số file input đã prepare (proxy changed-inputs cho join; identity chính xác vẫn nằm trong bundle identity) |
| `diagErrors` | số lỗi cấu trúc của compile (tóm tắt structured diagnostics; chi tiết vẫn trên stdout/stderr của invocation) |

`cache` chỉ xuất hiện trên các row compiler thật sự chạy (serve/editor/
shadow); row `stock-direct` không có để tránh nhiễu join.

### Join lại được

`scripts/p11-join-observatory.py` nay in thêm `editor/cache/sources/
diagErrors` cho mỗi row telemetry trong cửa sổ spawn. Một Run điển hình:
dòng `spawn … trace=fc-… editor=… parts=…` trong dedupe log, cùng trace và
editor digest trong row telemetry với `cache=hit|miss` tường minh.

## Thay đổi đã land

- Go: `session.Result.CacheHit` (+archguard ratchet 3→4 kèm lý do),
  `VerifiedBundle.CacheHit()`, plumbing qua backend; `studiowrap`
  telemetry thêm `editorDigest/cache/sources/diagErrors`, stamp ở cả
  editor và shadow paths; wrapper đọc `FCC_EDITORGEN_DIGEST`.
- JS: `compile-dedupe` mint trace, tính digest tại spawn, log
  trace/editor/parts; `defaultKey` nhận thêm `partsOut` tuỳ chọn
  (key derivation không đổi một bit).
- Công cụ: `p11-join-observatory.py` hiển thị các trường mới.

## Kiểm chứng đã chạy

- Test đỏ→xanh: session pin `CacheHit` false lần đầu / true lần hai;
  studiowrap pin `editorDigest/cache=miss/sources>=1` từ env + cold cache;
  dedupe pin mint/preserve trace (kể cả quy ước `-c`), digest env bằng
  SHA-256 của symbol đã chuẩn hoá, và spawn log mang đủ
  `editor=/trace=/genSymbolNorm=/fcconfig=missing`.
- Full asar suite 63/63 (kể cả parity pin — runtime module không nằm trong
  candidate bytes), `node --check` sạch cho runtime.
- Toolchain/backend/session/studiowrap/archguard xanh + vet sạch.

## Chưa làm / để lại có chủ đích

- Chưa có vòng phản hồi compiler → editor (env trả về cho app.asar): stdout
  và exit code vẫn là kênh duy nhất chiều lên; structured diagnostics qua
  lại hai chiều là việc của Phase 12 UX khi editor có surface hiển thị.
- `generation` token do `LoadEditorSnapshot` trả ra vẫn bị vứt ở
  `backend/load.go` (ghi nhận ở 11.4) — không thuộc pairing này vì không
  có consumer join nào cần nó hiện tại; nối khi có surface tiêu thụ.
- App.asar đang cài trong Studio chưa chứa runtime mới (candidate
  `e410b9d2…`); cài ở lần restart Studio kế tiếp. Trace/digest sẽ bắt đầu
  xuất hiện trong telemetry từ lúc đó.

## Audit sau đợt (2026-12-30, cùng ngày)

- **Lỗi thật đã sửa**: digest được gắn ở entry nên lần "refresh" lúc spawn
  là no-op trên đường thường — regen khi đang xếp hàng sẽ cặp digest cũ
  với output mới, và `editor=` trong log lệch env. Fix: spawn chỉ ghi đè
  khi digest hiện tại là do dedupe tự gắn (`hadCallerDigest` phân biệt
  nguồn), có test queue-regen đỏ→xanh.
- **Runtime không đi qua `install:asar`**: candidate `app.asar` không chứa
  code của `compile-dedupe.js`; tầng runtime sống ở
  `LocalData/Utilities/_patchmods` và chỉ được đồng bộ bằng
  `asar-tool loader sync --source asar/v2/dist/runtime --dest … --allow-live --apply`.
  Bản trên đĩa Studio đã cũ từ 25/12 cho tới đợt cài này — tức runtime
  11.5 chưa từng được deploy bởi đường cài mặc định. Đã sync + hash-verify
  trong đợt audit; việc gộp bước sync vào installer chính thức là đầu việc
  cho 11.6/install-path consolidation, không âm thầm thêm vào đợt này.
- Các điểm còn lại của audit đều sạch: `diagErrors` đếm đúng diagnostic
  lỗi (`validationOf` chỉ lắp severity error), `cache=miss` trên compile
  lỗi là đúng ngữ nghĩa (hit không thể lỗi), trace của call bị coalesce
  dùng chung trace của spawn thật (đúng thiết kế một spawn một trace).
