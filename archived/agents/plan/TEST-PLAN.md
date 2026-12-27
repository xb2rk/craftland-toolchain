# Test Plan — `craftland-toolchain`

> **Cập nhật 2026-12-27:** `go test` unit/package/fixture chạy bình thường và bắt buộc (red-first). **T2/T3 (Project Full) chưa chạy** tới gate G8 trong `PHASE-8-GRAMMAR-FIRST-ROADMAP.md` + phép tường minh của chủ repo — xem `AGENTS.md §Luật test`. Tầng T2 dưới đây là trạng thái đích, không phải lệnh chạy hiện hành.

- **Ngày lập:** 2026-12-17
- **Mục tiêu:** mọi thay đổi hành vi có test thật, tái lập được, không "upload suông"; compiler mới được chứng minh tương đương stock ở biên output và fail-closed khi lệch.
- **Nguyên tắc:** T1 luôn xanh trên CI; T2/T3 là gate release/cutover; fixture nhỏ trong Git, corpus/evidence lớn ngoài Git.

---

## 1. Ba tầng test và gate

| Tầng                         | Cần gì                                                                      | Chạy ở đâu                                                | Thời gian mục tiêu                    | Gate                                               |
| ---------------------------- | --------------------------------------------------------------------------- | --------------------------------------------------------- | ------------------------------------- | -------------------------------------------------- |
| **T1 — Fast/self-contained** | Go, Node/prettier; fixture nhỏ trong `testdata/`                            | CI mỗi push/PR (`crafttool verify`)                       | < 30 s khi còn nhỏ, phấn đấu < 2 phút | Bắt buộc cho mọi commit/merge                      |
| **T2 — Differential oracle** | Binary stock đã pin + corpus thật (PVZ/DigAPet/Bee-Swarm/Fish-it) ngoài Git | Local / nightly / pre-release (`crafttool oracle` khi có) | Vài phút đến vài chục phút            | Bắt buộc trước khi promote dialect/project/cutover |
| **T3 — Studio/E2E/runtime**  | Craftland Studio + project thật + client thật cho Publish                   | Local/manual có checklist, ghi evidence                   | Thực tế theo phiên                    | Bắt buộc trước Preview cutover và Publish gate     |

Không được dùng kết quả "đã upload chạy tay" thay cho T1/T2 trừ khi có log + fixture + cách tái lập được lưu ngoài Git và trích dẫn trong `memory/EVIDENCE.md`.

---

## 2. T1 — Unit / golden / property / fuzz

### 2.1 Unit test theo package

- `internal/contract`: serialize/hash canonical ổn định, không phụ thuộc thứ tự map; field nào vào identity phải có test.
- `internal/dialect`: load/validate descriptor; từ chối descriptor thiếu/không khớp hash; implicit enum table lookup.
- `internal/compwire`: roundtrip encode/decode mọi message/field; unknown field/version fail-closed; golden bytes cho fixture nhỏ.
- `parser/lexer/index`: token/parse tree cho fixture ngữ pháp; lỗi cú pháp trả đúng vị trí/loại.
- `bind/ir`: resolution import/alias/decorator/type; `SymbolRef` giữ nguyên qua map order khác nhau.
- `alloc`: thứ tự cấp ID cố định; thêm/đổi khai báo làm lệch đúng như công thức; không phụ thuộc map iteration.
- `emit`: fixture nhỏ ra output canonical; manifest khớp graph/assembly; owner/PropID/event đồng bộ.
- `validate`: negative control — sửa PropID sang owner khác, xóa event edge, sai type/signature, manifest lệch, proof cũ, archive hỏng/thiếu file.
- `cache`: key canonical; namespace producer; stage/atomic/restore; verify digest; prune không xóa entry đang dùng; `StringCollection` bị từ chối nếu có trong archive.
- `wrapper`: parse argv/env giả lập Studio; route Preview/Publish/fallback; exit code; telemetry schema; lock project.

### 2.2 Fixture tối thiểu tự chế (committed)

Mỗi feature ngữ nghĩa có ít nhất một project mini trong `compiler/internal/.../testdata/` hoặc `compiler/testdata/fixtures/`:

- cấu trúc file/header/graph/assembly cơ bản;
- alias, enum, element enum, tuple, component/property, event;
- function pointer, `out var`, generic/template nếu có;
- decorator/platform/partial/async/tuple/indexed update;
- import/module/library; nhiều file; circular/invalid import;
- `EditorGen` + `BuiltinSymbol` + registry/profile tối thiểu;
- seed/debug/optimize ảnh hưởng output.

Mỗi fixture có:

1. source `.fcg` + snapshot metadata;
2. expected canonical output nhỏ (JSON/golden) được sinh từ oracle và review;
3. ít nhất một negative variant (lỗi tương ứng);
4. nếu ảnh hưởng ID/slot: test cache invalidation tương ứng;
5. nếu đi qua đường song song: test determinism 1/2/4 worker.

### 2.3 Property tests / bảng bất biến

- **Determinism:** cùng `PreparedInputs` chạy 2 lần, và với 1/2/4/8 worker → output byte-identical (và canonical equal với stock).
- **Cache key đủ rộng:** đổi lần lượt source body, thêm/xóa property/event, đổi owner, rename/xóa file, đổi EditorGen (gồm `editorSymbol`), đổi BuiltinSymbol/library, đổi profile/registry, đổi seed/debug/optimize/dialect/grammar/compiler hash/validator version → key phải đổi hoặc rebuild.
- **Không đổi key vô cớ:** worker count, log level, thứ tự map, temp/abs path không làm đổi key/output.
- **Fail-closed:** archive tamper/truncate/hash sai, proof stale/khác generation, producer khác namespace → miss/rebuild hoặc lỗi rõ ràng; không bao giờ trả bundle sai.
- **No leakage:** `StringCollection.json` không có trong cache archive/metadata.
- **Atomic:** mô phỏng lỗi/cancel giữa stage → không để lại entry HIT được; lần sau rebuild đúng.

### 2.4 Fuzz targets

| Target                 | Input                      | Bất biến                                             |
| ---------------------- | -------------------------- | ---------------------------------------------------- |
| `FuzzLexerParser`      | bytes nguồn FCG            | không panic; lỗi có vị trí; không treo               |
| `FuzzCompwire`         | bytes wire                 | decode lỗi sạch hoặc roundtrip ổn định               |
| `FuzzCacheArchive`     | bytes archive/manifest giả | verify fail-closed; không panic/không path traversal |
| `FuzzSnapshotManifest` | JSON/manifest giả          | không panic; reject field thiếu/sai chuẩn            |

- CI chạy fuzz smoke 30–60 giây mỗi target (corpus seed nhỏ trong repo). Local chạy lâu hơn khi sửa parser/codec/cache.

### 2.5 Quy tắc coverage

- Không đo thành tích bằng % dòng đơn thuần. Gate là **coverage theo feature/rule**:
  - mỗi rule parser/feature dialect có positive + negative test;
  - mỗi diagnostic class có ít nhất 1 fixture;
  - mỗi wire field/schema có roundtrip + invalid test;
  - mỗi chiều cache key có test invalidation;
  - mỗi bug fix có regression fixture.
- Có thể báo % dòng như thông tin tham khảo (`go test -cover`), nhưng gate feature quan trọng hơn; lệch coverage phải hiện trong gap report.

---

## 3. T2 — Differential oracle với compiler stock

### 3.1 Oracle cố định

- Compiler chuẩn: `fccompile_external_OB56.exe`, SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (1.14.0, Go 1.21.13).
- Đường dẫn máy: `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release\fccompile_external_OB56.exe`.
- Trước mỗi lần chạy oracle: ghi SHA/version/ngày vào `memory/EVIDENCE.md` hoặc log evidence; binary stock phải build `-g -d` hoặc `-g` tùy case, chạy trên **bản sao sạch** với project output dir mới.
- Stock ID không tất định giữa các lần chạy (map iteration) → **không so raw byte với stock**; so canonical (tên/owner/binding/operand/manifest/exit/diagnostic class). Emitter phải tất định (byte-identical với chính nó giữa các worker).

### 3.2 Corpus

- **Corpus thật (ngoài Git):** `corpus/projects/{pvzfcc,digapet,beeswarm,fishit}` + manifest `corpus/manifest.json` ghi hash/nguồn/ngày. Không commit project game lớn.
- **Corpus mở rộng:** thêm project mới chỉ cần khai báo trong manifest + chạy `crafttool oracle` (khi có) — không sửa code test.
- **Biến tấu từ PVZ** (mutation generator có kiểm soát):
  - sửa literal/thân hàm;
  - thêm/xóa/sửa property, event, component;
  - đổi owner/PropID (gồm case sai owner cố ý);
  - rename/xóa file, đổi import/module;
  - đổi decorator/platform/feature flag;
  - đổi EditorGen (gồm `editorSymbol`), seed, debug/optimize;
  - lỗi cú pháp và lỗi ngữ nghĩa có chủ đích.
- **Minimize:** case thất bại/corpus lớn được thu nhỏ thành fixture T1 nhỏ nhất tái hiện; lưu fixture + expected vào `testdata/` (không giữ cả project trong test).
- **DigAPet lưu ý:** stock có thể từ chối vì lý do client/server; emitter phải từ chối **cùng loại/lỗi**, không được compile "lén" qua.

### 3.3 So sánh gì

| Hạng mục           | Cách so                                                                                                         |
| ------------------ | --------------------------------------------------------------------------------------------------------------- |
| Exit/accept-reject | Cùng accept/reject; nếu reject khác, so loại lỗi + vị trí                                                       |
| Graph/assembly     | Canonical theo tên + owner + operand + type + default + debug pos                                               |
| Manifest           | `GraphID2Path`, `ScriptDepend`, `PartialPropItems`, `ElementEnumValueIDs`, `ForceExportScripts`, `ModuleDepend` |
| Binding            | Cặp owner/PropID ở manifest **và** operand wire; type/event/signature binding                                   |
| Diagnostics        | Cùng class; vị trí cùng file/line; khác wording phải map qua `diagnosticMap`                                    |
| Determinism        | Emitter 1/2/4/8 worker byte-identical; stock chỉ cần canonical                                                  |

### 3.4 Gate T2

- 4 corpus chính + fixture mini + mutation suite chạy xong.
- Ma trận carrier `TestParityCarrierMetadataWithStock` của `crafttool parity` đọc `BuiltinSymbol.json` và khai báo `.fcc` từ cùng toolchain. Kiểm hai chiều với operand trực tiếp và EditorGen, thêm ca cùng base khác Type ID. `TestCarrierIdentityWithStock` kiểm các biên initializer, cast, callback, toán tử, return và nullability.
- Mọi khác biệt được giải thích hoặc thành bug/fixture mới; không còn diff chưa phân loại thuộc dialect đã promote.
- Kết quả lưu `evidence/oracle/<date>/summary.json` + log; tóm tắt vào docs/CHANGELOG.

---

## 4. T3 — Studio/E2E/runtime

### 4.1 Kịch bản E2E

- Wrapper mới nhận invocation giả lập Studio (argv/env/temp dir) → route, exit code, output tree, telemetry đúng.
- Studio thật mở project PVZ:
  - compile lần đầu (cold),
  - compile lại không sửa gì (HIT),
  - sửa thân 1 file → warm-edit (chỉ parse lại file đổi + phụ thuộc cần thiết),
  - đổi EditorGen/registry,
  - đổi atlas/prefab (đảm bảo không phá cache compiler),
  - Run Game smoke.
- Hai build/editor đồng thời trên cùng project/máy → lock, không ghi đè cache/staging.
- Rollback: pin binary cũ, chạy lại, xác nhận hành vi cũ; không lẫn cache root.
- Publish: chạy Publish vẫn stock direct; khi Track B3 xanh mới bật emitter nếu có ADR.

### 4.2 Metrics ghi lại

- Wall time cold/HIT/warm-edit; p50/p95 qua nhiều lần; peak RSS; số lần spawn compiler; số file parse lại; renderer stall (nếu đo được).
- So sánh trước/sau từng tối ưu; lưu log ngoài Git, tóm tắt số vào `memory/EVIDENCE.md`.

---

## 5. CI và lệnh chuẩn

```text
crafttool bootstrap      # kiểm tra toolchain + npm ci
crafttool doctor         # in version tool + file bắt buộc
crafttool verify         # gofmt + go vet + go test + prettier check (T1)
crafttool verify --skip-format
```

- CI workflow `verify.yml` chạy trên Windows (môi trường đích), cài Go theo `compiler/go.mod`, Node 24, `npm ci`, rồi `crafttool verify`.
- Khi có `crafttool oracle`/`bench` (R1/R2), thêm job/script riêng cần biến môi trường `FCC_ORACLE_STOCK`/`FCC_CORPUS_ROOT`; CI mặc định không fail nếu thiếu oracle, nhưng release checklist bắt buộc T2/T3.
- Mọi bug fix/feature thêm test tương ứng trong cùng commit/PR; không nhận thay đổi chỉ sửa golden mà không có lý do oracle.

---

## 6. Cách lưu evidence

- Trong Git: plan, ADR, fixture nhỏ, manifest hash, tóm tắt kết quả, link tới evidence ngoài Git (nếu có).
- Ngoài Git (`evidence/` ignore): log đầy đủ, output corpus, JSONL telemetry, dump REA/Ghidra, benchmark profile.
- Mẫu ghi trong `memory/EVIDENCE.md`: ngày, người/session, binary SHA, extension/Studio version, lệnh, kết quả, kết luận, fixture đi kèm.
