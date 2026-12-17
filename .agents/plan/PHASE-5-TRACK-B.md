# Phase 5 — Track B: ASAR / loader / patchmod / WASM / devtools

- **Trạng thái:** Active (B0 + B1 loader host hoàn tất; B2 module runtime còn lại + spec port là bước tiếp theo).
- **Ngày mở:** 2026-12-18.
- **Phụ thuộc:** Track A không bắt buộc; Track B chạy song song trong worktree riêng.
- **Nguyên tắc:** full TypeScript cho code của mình; stock `app.asar`/`gameview`/`editorview`/WASM chỉ đọc và patch, không rewrite.

## 1. Quyết định kiến trúc

1. **Một ngôn ngữ cho Track B: TypeScript.** Source TS, build ra JS/CJS cho Electron loader/CLI. Không trộn Go/Python/JS trong unit Track B.
2. **ASAR codec tự viết bằng TS**, không dùng `@electron/asar` trong production. `@electron/asar` chỉ có thể là dev oracle nếu cần, kèm ADR.
3. **Stock target: bản live mới nhất**, copy ra ngoài Git, hash trước khi dùng. Không sửa live.
4. **Big-bang kiến trúc, port hành vi theo vertical slice.** Hoàn chỉnh từng unit (`asar/` trước), nhưng mỗi spec/loader module phải qua gate byte-parity/test.
5. **Không rewrite stock bundle** `gameview`/`editorview`/`index`/`background.js`. Audit bằng REA/Ghidra, tối ưu bằng loader module hoặc spec patch.
6. **ADR-004 vẫn hiệu lực:** các spec cache-server/cache-ram/cache-headers/cache-diagnostic/server-tuning/cache-server-v2 bị deny-list, không revive nếu chưa có evidence mới + ADR.

## 2. Stock pin hiện tại

| Artifact             | SHA-256                                                            |        Size | Ghi chú                                          |
| -------------------- | ------------------------------------------------------------------ | ----------: | ------------------------------------------------ |
| `resources/app.asar` | `50f8678cf434c15d1019f937fc6942a03c2003a5b391c04149ab4a672b157c03` |  71,751,535 | Studio `1.20.4813431`; không có dấu loader/patch |
| `EditorApp.wasm`     | `8e069aa3b6be5f35ebbd8e3794cee11ccbc22c980707da737def195d97fd2758` |  49,831,350 | khớp hash pin cũ                                 |
| `GameApp.wasm`       | `b2ef54b75b61bfa57202c9bada33429f35bf3935baa4ee54bd51aea745c089b9` | 122,463,715 | khớp hash pin cũ                                 |

Bản copy ngoài Git: `evidence/track-b/stock/app-50f8678c.asar`.
Hash inventory cũ: `evidence/track-b/inventory/old-track-b-sha256.txt`.
Codec TS đã chứng minh: `leaves=630`, `unchanged_repack=byte-identical`.

## 3. Inventory repo cũ

Nguồn: `C:\Users\N0BODY\Documents\Git\craftland-patcher` @ `phase3/emit` `3ad503c1bd8d5806c5cf3e6c828b5b2a3515fc27`. `asar-loader/` và `asar-patches/` không còn file tracked; nguồn thật là `asar/` + Go packages bên dưới.

| Nhóm                   |   Số lượng | Nguồn chính                                                                                                                  | Đích / quyết định                                                 |
| ---------------------- | ---------: | ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| Loader runtime modules |          8 | `asar/runtime/modules/`                                                                                                      | Port sang TS module contract trong `asar/src/loader/modules/`; B1 |
| Bootstrap snippets     |          2 | `asar/runtime/snippets/`                                                                                                     | Port TS → JS inject; B1                                           |
| Runtime manifest       |          1 | `asar/runtime/manifest.json`                                                                                                 | Schema TS + loader sync; B1                                       |
| Active/aux spec data   |          5 | `asar/specs/{active,anchor-allowlist,dupscan-allowlist,signatures}.json`                                                     | Port schema/selection/anchor trước; signature/dupscan B1/B2       |
| Patch specs gốc        |         40 | `asar/specs/*.spec.json`                                                                                                     | Inventory; chỉ port spec đã review, deny-list loại                |
| Superseded specs       |         11 | `asar/specs/superseded/`                                                                                                     | Freeze/retire; không port mặc định                                |
| Trial specs            |         11 | `asar/specs/trials/`                                                                                                         | Inventory; chỉ promote sau gate live                              |
| Loader tests           |          7 | `asar/tests/loader/`                                                                                                         | Port harness B1, chạy trên built JS                               |
| Feature harnesses      |         25 | `asar/tests/harnesses/`                                                                                                      | Inventory; port theo feature sau B1                               |
| WASM/bench tools       |          4 | `asar/tools/`                                                                                                                | Port sang `lab/wasm/`; không production                           |
| Phase310 bridge        |          4 | `asar/phase310-*`                                                                                                            | Retire sau khi wrapper mới tự route Preview; không port           |
| ASAR Go codec          | ~1 package | `internal/asar/`                                                                                                             | Oracle hành vi; TS rewrite đã có core                             |
| ASAR Go build pipeline | ~1 package | `internal/asarbuild/`                                                                                                        | Oracle; TS CLI đã có build/verify/extract                         |
| Spec engine Go         |    ~6 file | `internal/specs/`                                                                                                            | Oracle; TS load/select/apply/chunk/anchor đã có                   |
| Loader Go tooling      |    ~6 file | `internal/loader/`                                                                                                           | Oracle; TS loader sync/build B1                                   |
| CLI Go                 |    ~4 file | `internal/cli/{asar,loader,verify_asar}.go`                                                                                  | Oracle; TS CLI B0                                                 |
| Tài liệu               |   ~10 file | `ADR-005`, `APP-ASAR-REFACTOR-PLAN`, `SPEC-INVENTORY`, `v2-asar-loader`, `U11-RUNTIME`, `UPDATE-STUDIO`, `TOOLING-MIGRATION` | Đọc/đối chiếu; không copy                                         |

### 3.1 Disposition theo nhóm

- **Port ngay (B0/B1):** runtime loader contract + 2 snippet, manifest, active/anchor data, loader tests, ASAR codec/spec/CLI.
- **Port có điều kiện (B1/B2):** 8 module runtime (từng module phải có harness/fail-safe); 40 spec gốc theo inventory và active set; signature/dupscan gates.
- **Freeze/retire:** 11 superseded spec; cache-server variants; phase310 bridge; artifact/output cũ.
- **Lab only:** 4 tool WASM/benchmark; trial spec profiling; không đưa dependency WABT vào production.
- **Không port:** stock `gameview`/`editorview`/`index`/`background.js`; chỉ patch/audit.

## 4. Kiến trúc unit `asar/`

```text
asar/
  package.json / tsconfig.json / tsconfig.runtime.json / tsconfig.modules.json
  src/
    asar/       archive reader/writer, integrity, text replacement
    specs/      types, load/validate, select/active, chunk resolver, apply, anchor lint
    loader/     manifest, anchors/gen-spec, sync, verify-anchors, verify-candidate
    util/       path guards
    build/      runtime asset copy
    cli.ts
  runtime/
    snippets/   main-loader.ts, renderer-loader.ts (TS → dist/runtime/snippets/*.js)
    modules/    warn-off.ts (TS CommonJS → dist/runtime/modules/*.js)
    manifest.json
    types.d.ts  ambient PatchmodApi
  test/         archive/specs/CLI/loader harness + stock optional integration
  dist/         generated JS (ignored; dist/runtime = layout để sync)
```

- Codec: parse/repack byte-identical, integrity SHA256 4 MiB chỉ cho leaf thay thế.
- Spec: `chunk:<id>`, `name:<prefix>`, literal path; anchor count; `replace_file` SHA-256 pin; cumulative order.
- Loader: snippet TS build riêng (`tsconfig.runtime.json`, `tsconfig.modules.json`); manifest + sync + gen-spec + verify-anchors + verify-candidate; CLI `loader gen-spec|sync|verify-anchors|build|verify-candidate`.
- CLI: `list`, `extract`, `verify`, `build`, `specs list|validate`, `loader ...`.
- Gate hiện tại: `npm test` 36/36 pass; stock 630 leaf repack byte-identical; B1 candidate 19/19 check pass.

## 5. Thứ tự migration và gate

### B0 — Inventory + ASAR core (hoàn tất, commit `fb1d353` / `8fa13d9`)

- [x] Worktree/branch riêng.
- [x] Snapshot + hash stock live.
- [x] Inventory nhóm/file/hash cũ.
- [x] TS ASAR codec + spec engine + CLI core.
- [x] Test synthetic + stock repack byte-identical.
- [x] Tài liệu inventory nhóm/file/hash (file này + `evidence/track-b/inventory/old-track-b-sha256.txt` ngoài Git).
- Gate: không đụng Track A; `npm test` 12/12 xanh; stock repack byte-identical (`leaves=630`).

### B1 — Loader/runtime parity (host hoàn tất; module đơn lẻ chuyển B2)

- [x] Snippet main/renderer viết bằng TS (`runtime/snippets/*.ts`) → build JS inject (`dist/runtime/snippets/*.js`), không maintain JS tay.
- [x] Manifest schema + validator + context selector (`src/loader/manifest.ts`).
- [x] `loader gen-spec`: sinh spec từ built snippets + 4 anchor M1/R1; verify anchor trên stock live (mỗi find đúng 1 lần toàn cục).
- [x] `loader build`: chỉ nhận spec id `loader`, bắt buộc repack unchanged, verify reparse 630 leaf, từ chối live install dir.
- [x] `loader verify-candidate`: 7 nhóm check (diff đúng leaf, snippet verbatim, strings, external markers, anchor-only proof, `node --check`), ghi JSON report.
- [x] `loader sync`: dry-run mặc định, `--apply` copy + SHA-256 verify, preserve file lạ, guard live install (exit 2 usage / 1 verify).
- [x] Harness host fail-safe: `DISABLE`, missing/corrupt manifest, module throw cách ly, idempotency, context filter, stockPackage verbatim; chạy trên built JS trong `vm`, không cần live Studio.
- [x] Module đầu tiên port TS: `warn-off` (`runtime/modules/warn-off.ts` + unit test).
- [x] Gate B1 trên stock live: candidate `f9899983…` dài 71.783.820 bytes (delta +32.285), 4 leaf patched, 19/19 check pass, live Studio hash không đổi.
- Chuyển B2: 7 module còn lại (`compile-dedupe`, `freeze-guard`, `read-probe`, `cache-uptodate`, `log-method-filters`, `startup-cache`, `_proto-scan`) + 6 file test đơn vị tương ứng.

### B2 — Module runtime còn lại + spec port + gates

- Port 7 module runtime còn lại kèm harness đơn vị (6 test file còn lại của repo cũ); cập nhật `runtime/manifest.json` và `stockPackage`.
- Port 40 spec gốc theo inventory; loại superseded/deny-list; re-baseline anchor trên stock `50f8678c` (no-throttle + warn-off static đã xác nhận có trên stock mới).
- Signature dispositions + dupscan gates (nếu cần) trên stock thật.
- Mỗi spec: build `--only`, verify leaf, `node --check`; ghi hash.
- Gate: active set build + verify; spec không áp nhầm; reject diagnostics rõ.

### B3 — Publish package runtime gate

- Chỉ mở Publish khi có ADR + gate runtime đầy đủ; mặc định compiler Publish vẫn stock direct.
- Không thuộc B0/B1.

### B4 — WASM lab

- Port 4 tool profiling vào `lab/wasm/`; hash-pin EditorApp/GameApp.
- WABT/REA chỉ lab; không dependency production.
- Gate: chạy trên copy, không ghi live; ghi blocker nếu thiếu WABT.

### B5 — Devtools

- `fc-format`/`fclint`/extension sau khi ASAR/loader ổn định; corpus edge case.

## 6. Rủi ro / open questions

- **Signature/dupscan gates:** chưa port trong B0/B1; cần trước khi build production đầy đủ. Sẽ port trong B2.
- **Loader live parity:** cần Studio đóng + user duyệt; B1 đã chứng minh host + candidate trên bản copy/harness, chưa sync vào live (`loader sync` mặc định dry-run và chặn live dir).
- **Module runtime:** mới port `warn-off`; 7 module còn lại chưa port, nên `dist/runtime/manifest.json` hiện chỉ khai báo `warn-off`. Candidate B1 vì vậy là loader-host candidate (inject 4 anchor), chưa kèm external modules.
- **Spec anchors:** bản live 1.20 lệch anchor so với spec cũ; no-throttle và warn-off static đã xác nhận còn trên stock `50f8678c`; các spec khác phải build `--only` lại, không copy mù. `R-tail-editor` INFO anchor không còn (0 hit) — chỉ INFO, không ảnh hưởng gate.
- **ASAR numeric-like keys:** codec hiện dựa trên thứ tự key của JS object; stock hiện không có key số. Nếu gặp archive có key số, cần ordered JSON parser (ghi nhận, chưa cần).
- **Node/TS build:** `dist/` ignored; release phải build trước khi sync loader.
- **Không sửa file Track A**; mọi thay đổi docs dùng chung do main session merge sau.
