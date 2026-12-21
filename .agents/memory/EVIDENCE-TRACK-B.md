# Evidence — Track B

- **Ngày mở:** 2026-12-18
- **Quy tắc:** append-only; log/artifact lớn ngoài Git (`evidence/track-b/`), chỉ tóm tắt/hash trong Git.

## E-TB-001 — B0 inventory + ASAR codec TS clean-room

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; Node v24.22.3; npm 12.0.2; TypeScript 5.9.3; repo `craftland-toolchain-track-b`, branch `track-b/phase-b0` từ `main @ 6dc57d2`.
- **Mục tiêu:** dựng Track B độc lập; inventory repo cũ; chứng minh codec ASAR TS đọc/repack byte-identical trên stock live trước khi port spec/loader.
- **Lệnh:**
  - `git worktree add ... -b track-b/phase-b0`
  - Hash + copy `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\app.asar` → `evidence/track-b/stock/app-50f8678c.asar`
  - Hash inventory repo cũ (`asar/` + Go builder/docs) → `evidence/track-b/inventory/old-track-b-sha256.txt` (124 file)
  - `cd asar && npm install --no-audit --no-fund && npm test`
  - `node dist/src/cli.js verify ..\evidence\track-b\stock\app-50f8678c.asar`
  - `node dist/src/cli.js list ..\evidence\track-b\stock\app-50f8678c.asar`
- **Kết quả:**
  - Stock live: `resources/app.asar` SHA-256 `50f8678cf434c15d1019f937fc6942a03c2003a5b391c04149ab4a672b157c03`, 71,751,535 bytes; Studio package `1.20.4813431`; không thấy marker `__patchLoader`/`_patchmods`/`__fcU4` → dùng làm stock base.
  - WASM: `EditorApp.wasm` `8e069aa3…` (49,831,350 bytes), `GameApp.wasm` `b2ef54b7…` (122,463,715 bytes) — khớp hash pin cũ.
  - Repo cũ: 99 file tracked trong `asar/` (8 runtime module, 2 snippet, 40 spec gốc, 11 superseded, 11 trial, 7 loader test, 25 harness, 4 tool, 4 phase310); `asar-loader/`/`asar-patches/` không còn file tracked.
  - Codec TS: parse stock `leaves=630`, `headerSize=37131`, `dataBase=37148`; repack unchanged **byte-identical**.
  - `npm test`: 12/12 pass (archive, integrity, text rules, chunk/name resolver, spec load/validate/select, apply/replace_file pin, anchor lint, CLI build/verify/deny-list, stock integration).
- **Kết luận:** B0 core đạt gate kỹ thuật: ASAR codec/spec engine TS clean-room hoạt động trên stock live, không cần Go/`@electron/asar`; chưa sửa live Studio. Tiếp theo B1 loader runtime + harness.
- **Fixture/test/ADR cập nhật:** `asar/package.json`, `asar/tsconfig.json`, `asar/src/**`, `asar/test/**`, `.agents/plan/PHASE-5-TRACK-B.md`; inventory/hash ngoài Git `evidence/track-b/`.

## E-TB-002 — B1 loader host parity (+ warn-off) trên stock live

- **Ngày:** 2026-12-18
- **Mục tiêu:** port snippet main/renderer, manifest, gen-spec, sync, verify-anchors, verify-candidate sang TS; chứng minh fail-safe và candidate loader xây được trên bản copy stock live mà không đụng live Studio.
- **Thay đổi chính:**
  - `runtime/snippets/{main-loader,renderer-loader}.ts` → build `dist/runtime/snippets/*.js` (module none, IIFE, không `"use strict"` toàn file); `runtime/types.d.ts` ambient `PatchmodApi`; `runtime/manifest.json` (version 1, `stockPackage` 1.20.4813431, `warn-off` renderer).
  - `runtime/modules/warn-off.ts` (port đầu tiên; CommonJS export function) → `dist/runtime/modules/warn-off.js`.
  - `src/loader/{manifest,anchors,genSpec,sync,verifyAnchors,verifyCandidate,types}.ts`; `src/util/path.ts` (`isInside`); `src/build/{assets,copy-assets}.ts`; `specs/load.ts` thêm `loadSpecFile`.
  - `src/cli.ts`: nhóm lệnh `loader gen-spec|sync|verify-anchors|build|verify-candidate`; `SyncError` map exit 2 (usage) / 1 (verify).
  - Build: `npm run build` chạy 3 tsconfig (`tsconfig.json`, `tsconfig.runtime.json`, `tsconfig.modules.json`) + copy manifest.
- **Lệnh (chạy trong `asar/`):**
  - `npm run typecheck && npm test`
  - `node dist/src/cli.js loader gen-spec --runtime dist/runtime --out ..\evidence\track-b\work\loader.spec.json`
  - `node dist/src/cli.js loader verify-anchors --stock ..\evidence\track-b\stock\app-50f8678c.asar --spec ..\evidence\track-b\work\loader.spec.json`
  - `node dist/src/cli.js loader build --stock ..\evidence\track-b\stock\app-50f8678c.asar --spec ..\evidence\track-b\work\loader.spec.json --out ..\evidence\track-b\work\app.loader-candidate.asar --output-dir ..\evidence\track-b\work --studio-dir "C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio"`
  - `node dist/src/cli.js loader verify-candidate --stock ... --candidate ... --spec ... --output-dir ..\evidence\track-b\work --report ..\evidence\track-b\work\loader-verify-report.json`
  - `node dist/src/cli.js loader sync --source dist/runtime --dest ..\evidence\track-b\work\_patchmods` (dry-run)
  - Log ngoài Git: `evidence/track-b/logs/loader-e2e.txt`; hash live sau B1: `evidence/track-b/logs/live-sha256-after-b1.txt`.
- **Kết quả:**
  - `npm test`: **36/36 pass** (4 archive + 5 specs + 3 CLI core + 10 loader snippets/warn-off harness + 4 manifest + 3 gen-spec + 3 sync + 4 CLI loader).
  - Anchors trên stock live: `background.js` (count 1), `name:editorview` → `js/editorview.31a63902.js` (1), `name:gameview` → `js/gameview.a35efc85.js` (1), `name:index` → `js/index.de131b07.js` (1); global window JS count = 1 cho cả 4. INFO `R-tail-editor` = 0 (không fatal). `no-throttle` anchor `a.contextIsolation=!1;` count 1; `chunk:6867` → `js/common~E.74abf070.js`; warn-off original find 2 hit (`common~E` + `gameview`) — khớp spec cũ.
  - Candidate loader: size 71.783.820 bytes (delta +32.285), sha256 `f9899983cf7f68a8efe080c9e5ac5ea0bb618cd0ac4eb061a8ad1fd3a4cdb2a4`; 4 leaf patched (`background.js` 3.802.839→3.808.115, editorview 3.674.653→3.683.380, gameview 1.941.435→1.950.162, index 1.135.196→1.143.923); reparse 630 leaf, 0 mismatch.
  - `verify-candidate`: **19/19 check PASS** — diff đúng 4 leaf, snippet verbatim, strings main 8/renderer 10, không có external marker (`__patchmodDedupe`/`compile-dedupe`/`__patchmodWarnOff`/`Send UpdateResourceByData to Unity"]`), anchor-only proof 4 leaf, `node --check` cả 4 leaf exit 0; report JSON `ok=true`, `failures=[]`.
  - `loader sync` dry-run: plan 2 file (`manifest.json` 177 bytes, `modules/warn-off.js` 1.487 bytes), không tạo thư mục đích.
  - Live Studio hash sau B1 trùng khít `live-sha256.txt` (app.asar, EditorApp.wasm, GameApp.wasm không đổi).
- **Kết luận:** Gate B1 đạt: loader host parity chạy trên built JS, candidate loader-only verify đủ 7 nhóm check, không sửa live Studio. Module `warn-off` đã port kèm unit test; 7 module còn lại + 6 test đơn vị chuyển B2 cùng spec port.
- **Fixture/test cập nhật:** `asar/runtime/**`, `asar/src/loader/**`, `asar/src/util/path.ts`, `asar/src/build/**`, `asar/src/cli.ts`, `asar/src/specs/load.ts`, `asar/test/loader/*.test.ts`, `asar/tsconfig.runtime.json`, `asar/tsconfig.modules.json`, `asar/package.json`.

## E-TB-003 - B2 module runtime đầy đủ + spec catalog + signature/dupscan/anchor/module audit gates

- **Ngày:** 2026-12-18
- **Mục tiêu:** port 7 module runtime còn lại sang TypeScript kèm harness + differential oracle; port signature/dupscan/stage gates và catalog spec; chứng minh active-set candidate build + strict gates trên bản copy stock live mà không sửa live Studio.
- **Thay đổi chính:**
  - `runtime/modules/{_proto-scan,log-method-filters,cache-uptodate,freeze-guard,read-probe,startup-cache,compile-dedupe}.ts` (CommonJS export function; TS → `dist/runtime/modules/*.js`); `runtime/manifest.json` đủ 7 module + `stockPackage` 1.20.4813431, options `compile-dedupe.hostModuleId=87188`, `cache-uptodate.moduleId=80115`, `log-method-filters.moduleId=93161`; `read-probe` giữ dormant/opt-in bằng sentinel `read-probe.enabled` như cũ. `runtime/types.d.ts` cho `PatchmodApi.log` optional.
  - `src/specs/{signatures,dupscan,stage}.ts` port đầy đủ signature registry/evaluate/report + dupscan/allowlist + stage/trial/validate catalog.
  - `src/loader/audit.ts` + CLI `loader audit --stock --runtime [--specs]` (24 check: module files, helper, moduleId hint, DI container/token/factory/token name, loader disposition + marker).
  - CLI `build` thêm `--strict-dupes`, `--strict-signatures` (cùng `--strict-anchors`); `specs audit --stock --specs [--only/--exclude]`; `specs stage --specs --out`.
  - `asar/specs/`: copy catalog cũ (18 root spec + 11 trials + 11 superseded + aux `active.json`, `anchor-allowlist.json`, `dupscan-allowlist.json`, `signatures.json`), regenerate `loader.spec.json` từ TS snippets; `specs validate` OK (18 spec).
  - Test mới: `test/gates.test.ts` (signature/dupscan/allowlist), `test/loader/modules.test.ts` (7 harness module trên built JS), `test/loader/differential.test.ts` (8 module so JS cũ vs TS mới; oracle ngoài repo, skip nếu thiếu), `test/loader/audit.test.ts`, `test/specsCli.test.ts`.
- **Lệnh (chạy trong `asar/`):**
  - `npm run check` (typecheck + build + test)
  - `node dist/src/cli.js specs stage --specs specs --out ..\evidence\track-b\work\_specs`
  - `node dist/src/cli.js specs audit --stock ..\evidence\track-b\stock\app-50f8678c.asar --specs ..\evidence\track-b\work\_specs`
  - `node dist/src/cli.js loader audit --stock ..\evidence\track-b\stock\app-50f8678c.asar --runtime dist\runtime --specs ..\evidence\track-b\work\_specs`
  - `node dist/src/cli.js build --stock ..\evidence\track-b\stock\app-50f8678c.asar --specs ..\evidence\track-b\work\_specs --out ..\evidence\track-b\work\app.active-candidate.asar --extracted-dir ..\evidence\track-b\work\extracted-active --strict-anchors --strict-dupes --strict-signatures`
  - `node dist/src/cli.js loader sync --source dist\runtime --dest ..\evidence\track-b\work\_patchmods` (dry-run)
  - Log ngoài Git: `evidence/track-b/logs/{specs-audit,b2-stage,b2-active-build,module-audit,b2-sync-dryrun}.txt`, `b2-active-diff.json`, `live-sha256-after-b2.txt`.
- **Kết quả:**
  - `npm run check`: **typecheck sạch; 72/72 test pass**. Differential oracle: 8/8 module khớp hành vi với JS cũ (gồm fail-safe, allowlist, TTL, DI pre/post, strict preview, bypass, sentinel dormant, console filter).
  - `specs audit` stock `50f8678c`: **audit problems 0** — 24 selected / 5 skipped; anchor lint 24 short allowlisted / 0 unallowlisted; dupscan 18 replacement `duplicate-found-unpatched`, 28 uncovered / 28 allowlisted / 0 unallowlisted; signatures 26 hit / 0 missing / 0 stale.
  - `loader audit`: **24/24 check pass**, 0 failure (gồm compile-dedupe DI module 32492 → 4 hit, token 95228/factory 71727 → 3 hit, token name `reserved.mod.ugclanguage`, cache-uptodate 80115 → chunk:8349, log-method-filters 93161 → chunk:6867 + name:gameview; loader dispositions + markers khớp).
  - Active-set build với cả 3 strict gate: **pass**; candidate `a10fa55cf0d20dc542f3350a27e384c3d39b2a4919a49d5ab3ec093e0c7191c6`, 71.811.697 bytes (delta **+60.162**), 630 leaf, 11 leaf patched, reparse mismatch 0, extracted 11 leaf, `node --check` 11/11 pass. Danh sách leaf + size delta ở `b2-active-diff.json` (background.js +5365, editorview +18334, gameview +8860, index +8727, common~E +1005, common~ED +3271, common~. +11407, common~LGP -55, 1370 +490, 6907 +36, 8734 +378).
  - `loader sync` dry-run: plan 9 file (manifest.json 1035 bytes + 7 module + `_proto-scan.js` 1939 bytes; note `_proto-scan.js` không khai báo manifest nhưng sẽ sync verbatim và loader nạp qua relative require).
  - Live Studio hash sau B2 trùng `live-sha256.txt`: `app.asar` `50f8678c…` 71.751.535, `EditorApp.wasm` `8e069aa3…` 49.831.350, `GameApp.wasm` `b2ef54b7…` 122.463.715 — không đổi.
- **Kết luận:** Gate B2 đạt: toàn bộ module runtime TS có harness + differential parity, catalog spec staged/audit 0 problem, active-set candidate verify fail-closed với strict gates, live Studio không bị chạm. Tiếp theo B4 (WASM lab — blocker WABT chưa có) / B5 devtools, hoặc thử nghiệm cải tiến có kiểm soát sau B2.
- **Fixture/test cập nhật:** `asar/runtime/modules/*.ts`, `asar/runtime/{manifest.json,types.d.ts}`, `asar/src/specs/{signatures,dupscan,stage}.ts`, `asar/src/loader/audit.ts`, `asar/src/cli.ts`, `asar/specs/**`, `asar/test/{gates,specsCli}.test.ts`, `asar/test/loader/{modules,differential,audit,manifest}.test.ts`, docs plan/README.

## E-TB-004 - B4 WASM lab port + instrumentation trên pinned Editor/Game

- **Ngày:** 2026-12-18
- **Mục tiêu:** port 4 tool WASM/benchmark cũ sang TypeScript trong `lab/wasm/`, hash-pin EditorApp/GameApp, chứng minh instrumentation chạy trên bản pinned mà không ghi live.
- **Thay đổi chính:**
  - `lab/wasm/package.json` + `tsconfig.json` + `.gitignore` + lock riêng; scripts `build/typecheck/test/check/benchmark`.
  - `src/wasm.ts` (LEB128/reader/section/hash), `src/instrument.ts` (port `profile_editor_wasm` + `profile_game_wasm`), `src/inspectHud.ts` (port `inspect_hud_wasm`), `src/benchmarkAssetIO.ts` (port `benchmark_asset_io.cjs`), `src/cli.ts`.
  - Test synthetic wasm + benchmark fixtures: `test/{fixtures,instrument,inspectHud,cli,benchmark}.test.ts`.
  - `lab/wasm/README.md`, `lab/README.md` cập nhật trạng thái/lệnh/kết quả.
- **Lệnh:**
  - `cd lab\wasm && npm install && npm run check`
  - `node dist\src\cli.js profile-editor --input <live EditorApp.wasm> --out ..\..\evidence\track-b\work\wasm\EditorApp.fc-u5.wasm`
  - `node dist\src\cli.js profile-game --input <live GameApp.wasm> --out ..\..\evidence\track-b\work\wasm\GameApp.fc-u11.wasm`
  - `node dist\src\cli.js inspect-hud --input <live GameApp.wasm> --symbols <GameApp.symbols.json> --select 152686`
  - Log ngoài Git: `evidence/track-b/logs/{b4-editor-profile,b4-game-profile,b4-inspect-hud}.txt`, `b4-wasm-module-check.json`, `live-sha256-after-b4.txt`; output `evidence/track-b/work/wasm/`.
- **Kết quả:**
  - `npm run check`: **10/10 test pass**, typecheck sạch; synthetic module chứng minh instrument giữ export prefix, thêm `fc_*`, reject sai pin; inspect-hud decode direct call và refuse opcode lạ; benchmark helpers test extraction/scan.
  - Editor: input `8e069aa3…` 49.831.350 → output 49.831.891 bytes sha256 `e01be71c40f609740db9b78f155f846e8cc19dea2c9c6b4d856f5f76543b9204`; 537 import, 549 export, 11 `fc_*` metric.
  - Game: input `b2ef54b7…` 122.463.715 → output 122.464.083 bytes sha256 `5dd66651eb3b1517170bc8e5acc927da5385c097a32d2ba8992785bb94e36ce6`; 652 import, 1138 export, 8 `fc_*` metric.
  - `inspect-hud` `createWidget` id 152686 body 427 bytes: 20 direct-call edges (7× `il2cpp_codegen_initialize_runtime`, `UGCRuntime_InstantiateEntity`, `UGCHudPrefabMgr_GetHudWidgetID`, 2× `Dictionary_2_set_Item`, …).
  - Live hash sau B4 không đổi (app.asar + EditorApp/GameApp.wasm).
- **Kết luận:** B4 binary-level gate đạt; benchmark end-to-end chưa chạy vì thiếu project fixture + PVRTexTool; blocker decompile/audit WASM bằng REA vẫn do WABT chưa có, không ảnh hưởng instrumentation.
- **Fixture/test cập nhật:** `lab/wasm/**`, `lab/README.md`.

## E-TB-005 - B2.1 thử nghiệm cải tiến có kiểm soát (freeze-guard LRU + startup-cache bounded LRU)

- **Ngày:** 2026-12-18
- **Mục tiêu:** thử cải tiến runtime module sau khi B2 parity hoàn tất; chỉ giữ thay đổi nếu pass test + không phá hành vi thường.
- **Thay đổi:**
  - `runtime/modules/freeze-guard.ts`: negative-cache hit refresh thứ tự Map (LRU) thay vì FIFO thuần; expiry giữ nguyên, chỉ tác động khi cache chạm cap 1024.
  - `runtime/modules/startup-cache.ts`: thay `if (cache.size > MAX_ENTRIES) cache.clear()` bằng LRU bounded theo cả số entry (mặc định 4096) và tổng bytes (mặc định 64 MiB); hit refresh thứ tự; entry quá lớn `maxBytes` không được cache; manifest options `maxBytes`/`maxEntries` override được (default giữ hành vi cũ). Entry count/byte cap chỉ khác old JS ở điều kiện capacity thực tế.
  - Test mới trong `test/loader/modules.test.ts`: eviction giữ hot path cho freeze-guard; bounded LRU theo entry cap và byte cap cho startup-cache.
- **Lệnh:**
  - `cd asar && npm run check`
  - `node dist/src/cli.js loader audit --stock ..\evidence\track-b\stock\app-50f8678c.asar --runtime dist/runtime --specs ..\evidence\track-b\work\_specs`
  - `node dist/src/cli.js loader sync --source dist/runtime --dest ..\evidence\track-b\work\_patchmods` (dry-run)
  - Log cập nhật: `evidence/track-b/logs/{module-audit,b2-sync-dryrun}.txt`.
- **Kết quả:**
  - `npm run check`: **74/74 test pass** (thêm 2 test improvement); differential oracle 8 module vẫn pass ở scenario thường; typecheck sạch.
  - `loader audit`: **24/24 check pass**, 0 failure.
  - Sync dry-run: 9 file, `freeze-guard.js` 3215 bytes sha256 `bd433c6e…`, `startup-cache.js` 5384 bytes sha256 `ebb57e46…`; active candidate ASAR không đổi (snippets không đổi).
  - Live Studio hash không đổi.
- **Kết luận:** giữ cả hai cải tiến; divergence duy nhất ở capacity eviction (đã có test riêng), các scenario thường vẫn parity với JS cũ.
- **Fixture/test cập nhật:** `asar/runtime/modules/{freeze-guard,startup-cache}.ts`, `asar/test/loader/modules.test.ts`.

## E-TB-006 - Audit install/build/test, prettier và đối chiếu bản gốc

- **Ngày:** 2026-12-18
- **Mục tiêu:** kiểm tra độ đầy đủ của test/install/build so với bản gốc; sửa các gap thuộc phạm vi Track B; ghi rõ phần còn thiếu.
- **Việc đã làm:**
  - Clean install thật trong bản copy tạm không có `node_modules`/`dist`: `npm ci && npm run check` cho `asar` và `lab/wasm`.
  - `asar/test/archive.test.ts`: thêm 2 test port coverage từ Go `asar_test.go` — chấp nhận zero-size leaf share offset; reject archive truncated/gapped/too-small.
  - Chạy prettier 3.10.3 theo root config trên toàn bộ path Track B: sửa 21 file lệch format (gồm TS, `asar/specs/signatures.json`, plan). `signatures.json` chỉ đổi format, semantic JSON bằng bản cũ.
  - `asar/README.md`, `lab/wasm/README.md`: bổ sung quickstart cài đặt/build/check từ clone sạch, yêu cầu Node/npm, env test đầy đủ, full pipeline command, ghi rõ output ngoài live và gap đã biết.
  - Đối chiếu old oracle ngoài repo: dựng layout tạm `evidence/track-b/work/harness-run2` (old harnesses/runtime/specs/tools) + build trial-extended candidate bằng TS CLI từ full root+trials; chạy 24 harness cũ.
- **Lệnh/log ngoài Git:**
  - `evidence/track-b/logs/install-build-audit.txt`
  - `evidence/track-b/logs/trial-build.txt`, `harnesses-old-on-new-trial.txt`, `harnesses-old-on-new-v2.txt`, `harnesses-old-on-new.txt`
  - `evidence/track-b/work/trial-run/app.trial.asar` sha256 `228bb05a2d80a91ff5ce9ffec93ae0af757bcd3380cc0f62a9159ae455db4b31` (build từ stock copy, không ghi live).
- **Kết quả:**
  - Trong worktree đủ stock+oracle+staged specs: `asar` **76/76 pass**, typecheck sạch; differential 8/8; `lab/wasm` **10/10 pass**.
  - Clean copy không có artifact ngoài Git: `asar` **65 pass / 11 skip / 0 fail** (11 test stock/differential skip có chủ đích); `lab/wasm` 10/10.
  - Prettier check toàn bộ path Track B: sạch.
  - Old harness ad-hoc: **24/24 pass** trên trial-extended candidate (active-set chỉ 20/24 vì 4 harness cần trial spec không nằm trong `active.json`: `harness_r16_u4`, `harness_rg_runtime`, `harness_trial_atlas_sub`, `harness_ui_yield`).
  - Live Studio hash sau audit trùng baseline: `app.asar` `50f8678c…`, `EditorApp.wasm` `8e069aa3…`, `GameApp.wasm` `b2ef54b7…`; không ghi live.
- **Gap còn lại so với bản gốc (chưa làm):**
  - Test/tooling gốc chưa port vào `npm run check`: 24 feature harnesses, COW equivalence test (`accept.GenerateCowTest`), synthetic-stock generator/replay (`loader.GenerateSyntheticStock`), Go fuzz/bench (`fuzz_bench_test.go`, `dupscan_bench_test.go`), synthetic/loader test tương ứng.
  - CLI parity: `build --dry-run`, `--min-lit-len`, `--dup-max-chunks`, default stock discovery qua env/live, `loader gen-spec --check`/`--loader-dir`, alias `loader verify`/`loader anchors`, tên `asar validate`/`asar list` specs.
  - Release integration: verify release manifest/pin hash + runtime inventory (old `verify_asar.go`) chưa có trong unit TS.
  - Root `crafttool verify`/`.github/workflows/verify.yml` chưa chạy `asar`/`lab/wasm` unit checks (Track B không sở hữu `tools/`/`.github/`); root CI chỉ mới pass phần prettier sau khi format.
  - B3 publish package runtime gate chưa mở (theo kế hoạch); B4 WABT decompile/audit + benchmark E2E (thiếu fixture + PVRTexTool); B5 devtools deferred D-011; live Studio trial chưa làm (chỉ trên copy khi được duyệt).
- **Kết luận:** gate unit hiện tại đầy đủ cho phần đã port (core/loader/runtime/spec catalog/lab binary) và install/build tài liệu hóa đầy đủ; chưa ngang bằng 100% battery verify của bản gốc (feature harness/COW/synthetic/release/CI integration), đã liệt kê rõ trong plan.

## E-TB-007 - Port test/tooling (synthetic stock, COW, feature harness oracle) + CLI parity

- **Ngày:** 2026-12-18
- **Mục tiêu:** hoàn tất các gap test/tooling + CLI còn lại so với bản gốc sau E-TB-006.
- **Thay đổi:**
  - `asar/src/loader/synthetic.ts`: port `GenerateSyntheticStock` (Go `internal/loader/synthetic.go`) sang TS — sinh stock ASAR tối thiểu từ active spec set, mô phỏng apply cumulative, xử lý chained find, publish webpack runtime map cho `chunk:`/`name:` selectors; export ở `loader/index.ts`.
  - `asar/src/accept/cow.ts`: port `extractCowFn` + `GenerateCowTest` (`internal/accept/cow.go`); CLI `accept cow-test [--chunk] [--out]`; resolve chunk `common~.*.js` đúng luật không khớp `common~E`/`common~ED`.
  - `asar/src/cli.ts`: CLI parity — `--base`/`--specs-dir`/`--loader-dir` alias; `build --dry-run`; `--min-lit-len`/`--dup-max-chunks`; default stock discovery `CRAFTLAND_STOCK_ASAR` → `CRAFTLAND_STUDIO_DIR\resources\app.asar.stock-50f8678c` → `app.asar`; chặn ghi đè stock/live; `loader gen-spec --check`; alias `loader anchors`/`loader verify`; top-level `validate`.
  - Tests mới: `test/loader/synthetic.test.ts` (6 test gồm full catalog active set build+replay), `test/accept/cow.test.ts` (2 test), `test/stockAcceptance.test.ts` (trial candidate + COW + 24 old feature harness oracle), bổ sung `test/cli.test.ts`, `test/loader/cli.test.ts`.
- **Lệnh/log ngoài Git:**
  - `cd asar && npm run check` (worktree đủ stock+oracle): **88/88 test pass**, 0 fail, 0 skip; typecheck sạch.
  - Clean copy `npm ci && npm run check`: asar **76 pass / 12 skip / 0 fail**; `lab/wasm` **10/10 pass**.
  - `prettier --check` toàn bộ path Track B: sạch.
  - Log: `evidence/track-b/logs/tooling-cli-audit.txt`.
- **Kết quả chính:**
  - Synthetic stock full catalog active set (24 spec) apply + build/reparse/replay pass không cần stock thật.
  - Trial-extended candidate build từ TS CLI; COW test trên `common~.070a6b7d.js` đạt `COW TEST PASS` (5/5 case `clientEqual=true`, patched/stock unchanged); 24/24 feature harness cũ pass với runtime TS mới (old JS harness chỉ là oracle test/dev, skip nếu thiếu oracle).
  - CLI tests mới verify flags/alias/dry-run/default stock/guard/accept cow-test/gen-spec check/aliases.
  - Live Studio hash sau đợt này trùng baseline: `app.asar` `50f8678c…` 71.751.535; `EditorApp.wasm` `8e069aa3…` 49.831.350; `GameApp.wasm` `b2ef54b7…` 122.463.715.
- **Còn lại (chưa làm):** Go fuzz/bench tests (`fuzz_bench_test.go`, `dupscan_bench_test.go`); release manifest/pin hash + runtime inventory verify trong TS; root `crafttool verify`/CI chưa gọi 2 unit TS; B3 publish runtime gate chưa mở; B4 WABT decompile/audit + benchmark asset I/O E2E (thiếu fixture + PVRTexTool); B5 devtools deferred D-011; live Studio trial chưa làm (chỉ trên copy khi được duyệt).
- **Kết luận:** test/tooling + CLI parity theo danh sách E-TB-006 đã hoàn tất và tự động hóa trong `npm run check` (khi có stock/oracle), giữ boundary Track B, không đụng live.

## E-TB-008 - Release manifest/runtime-inventory helper, deterministic ASAR mutation test, handoff CI

- **Ngày:** 2026-12-18
- **Mục tiêu:** xử lý nốt các gap còn lại sau E-TB-007 mà không cần port Go fuzz/bench nguyên xi và không sửa ownership ngoài Track B: release pin verify trong TS, mutation test cho ASAR codec, ghi handoff CI cho Track A/main.
- **Thay đổi:**
  - `asar/src/release/manifest.ts` (export ở `src/index.ts`): port helper từ Go `internal/release/{release,runtime_test}.go` và phần verify của `internal/cli/verify_asar.go`:
    - `loadManifest` validate JSON schema (`version`/`artifacts`/`stock`/`features`/`runtime`), giữ `raw`, legacy manifest không có `runtime` load được với `runtime: undefined`.
    - `compilerSha` kiểm conflict `fccompile_real` vs `fccompile_real_live` (case-insensitive).
    - `sha256File` stream, `verifyArtifactPin` (SHA-256 + size dương nếu có), `verifyCandidateArtifact` (version manifest + `artifacts.app_asar_candidate`).
    - `inventoryRuntime` walk regular file, path posix sorted, SHA-256 + size; bỏ root `DISABLE` như user data, nested `modules/DISABLE` vẫn managed.
    - `verifyRuntimeInventory` / `verifyManifestRuntimePin`: fail deterministic khi missing/mismatch/extra (tóm tắt tối đa 3 path + `+N more`); legacy hoặc `runtime: []` trả `pinned: false` kèm inventory thực tế.
  - `asar/test/release.test.ts`: 11 test phủ sort/hash/size/path, tamper cùng size, lệch size, missing/extra, tóm tắt nhiều path, root/nested `DISABLE`, load legacy/pinned + reject JSON/shape lỗi, compiler conflict, artifact pin/version, runtime pin/legacy, không mutate file manifest.
  - `asar/test/archiveMutation.test.ts`: 3 test deterministic — 3 seed cố định × 600 mutations (truncate/delete/bit-flip/overwrite/header-size/header-JSON/insert/append), mọi truncation của archive hợp lệ, fixed malformed seeds; bất biến parse chỉ throw `AsarFormatError`, parse được thì extract→build→reparse lossless. Không port coverage-guided fuzzer/bench Go.
  - `asar/README.md`, `.agents/plan/PHASE-5-TRACK-B.md`: cập nhật trạng thái/gate/layout/API; ghi handoff CI rõ command cho Track A/main (không sửa `tools/`/`.github/`): sau root `npm ci`, thêm `npm --prefix asar ci`, `npm --prefix asar run check`, `npm --prefix lab/wasm ci`, `npm --prefix lab/wasm run check`; CI sạch kỳ vọng asar 90 pass / 12 skip, lab/wasm 10/10.
- **Lệnh/log ngoài Git:**
  - `cd asar && npm run check` (worktree đủ stock+oracle): **102/102 test pass**, 0 fail, 0 skip; typecheck sạch.
  - Clean copy `npm ci && npm run check`: asar **90 pass / 12 skip / 0 fail**; `lab/wasm` **10/10 pass**.
  - `prettier --check` toàn bộ path Track B: sạch.
  - Log: `evidence/track-b/logs/release-mutation-ci-audit.txt`.
- **Kết quả:** release manifest/runtime-inventory verify + mutation test đã tự động trong `npm run check`; handoff CI ghi trong plan/README; live Studio hash sau đợt này không đổi (`app.asar` `50f8678c…` 71.751.535; `EditorApp.wasm` `8e069aa3…` 49.831.350; `GameApp.wasm` `b2ef54b7…` 122.463.715).
- **Còn lại (không chặn):** Go benchmark/coverage-guided fuzz (`fuzz_bench_test.go`, `dupscan_bench_test.go`) chưa port (mutation test đã cover crash-safety); root CI/`crafttool verify` cần Track A/main nối theo handoff; B3 publish runtime gate chưa mở; B4 WABT decompile/audit + benchmark asset I/O E2E (thiếu fixture + PVRTexTool); B5 devtools deferred D-011; live Studio trial chưa làm (chỉ trên copy khi được duyệt).
- **Kết luận:** hoàn tất 1+2+3 của đợt gap cuối; mọi code Track B thuần TS, test không phụ thuộc artifact ngoài Git cho release/mutation, boundary ownership được giữ nguyên.
