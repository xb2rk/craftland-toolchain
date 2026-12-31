# Phase 5 — Track B: ASAR / loader / patchmod / WASM / devtools

- **Trạng thái:** Active (B0 + B1 + B2 + B2.1 + B4 binary-level + audit install/build/test + port test/tooling & CLI parity + release manifest/runtime-inventory helper + deterministic mutation test hoàn tất: 102/102 test asar khi có stock+oracle, 10/10 test lab/wasm, active-set candidate verify trên stock live; B5 devtools chờ grammar/CST compiler ổn định).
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

| Nhóm                   |   Số lượng | Nguồn chính                                                                                                                  | Đích / quyết định                                                                      |
| ---------------------- | ---------: | ---------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| Loader runtime modules |          8 | `asar/runtime/modules/`                                                                                                      | Port TS xong ở B1/B2: 7 manifest module + helper `_proto-scan`                         |
| Bootstrap snippets     |          2 | `asar/runtime/snippets/`                                                                                                     | Port TS → JS inject; B1                                                                |
| Runtime manifest       |          1 | `asar/runtime/manifest.json`                                                                                                 | Schema TS + loader sync; B1, full module list B2                                       |
| Active/aux spec data   |          5 | `asar/specs/{active,anchor-allowlist,dupscan-allowlist,signatures}.json`                                                     | Port schema/selection/anchor; signature/dupscan gates B2                               |
| Patch specs gốc        |         40 | `asar/specs/*.spec.json`                                                                                                     | Catalog port B2: 18 root spec + 11 trials staged; 11 superseded freeze; deny-list loại |
| Superseded specs       |         11 | `asar/specs/superseded/`                                                                                                     | Freeze/retire; không port mặc định                                                     |
| Trial specs            |         11 | `asar/specs/trials/`                                                                                                         | Inventory; chỉ promote sau gate live                                                   |
| Loader tests           |          7 | `asar/tests/loader/`                                                                                                         | Port harness B1, chạy trên built JS                                                    |
| Feature harnesses      |         25 | `asar/tests/harnesses/`                                                                                                      | Inventory; port theo feature sau B1                                                    |
| WASM/bench tools       |          4 | `asar/tools/`                                                                                                                | Port sang `lab/wasm/`; không production                                                |
| Phase310 bridge        |          4 | `asar/phase310-*`                                                                                                            | Retire sau khi wrapper mới tự route Preview; không port                                |
| ASAR Go codec          | ~1 package | `internal/asar/`                                                                                                             | Oracle hành vi; TS rewrite đã có core                                                  |
| ASAR Go build pipeline | ~1 package | `internal/asarbuild/`                                                                                                        | Oracle; TS CLI đã có build/verify/extract                                              |
| Spec engine Go         |    ~6 file | `internal/specs/`                                                                                                            | Oracle; TS load/select/apply/chunk/anchor đã có                                        |
| Loader Go tooling      |    ~6 file | `internal/loader/`                                                                                                           | Oracle; TS loader sync/build B1                                                        |
| CLI Go                 |    ~4 file | `internal/cli/{asar,loader,verify_asar}.go`                                                                                  | Oracle; TS CLI B0                                                                      |
| Tài liệu               |   ~10 file | `ADR-005`, `APP-ASAR-REFACTOR-PLAN`, `SPEC-INVENTORY`, `v2-asar-loader`, `U11-RUNTIME`, `UPDATE-STUDIO`, `TOOLING-MIGRATION` | Đọc/đối chiếu; không copy                                                              |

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
    specs/      types, load/validate, select/active, chunk resolver, apply, anchor lint, signatures, dupscan, stage
    loader/     manifest, anchors/gen-spec, sync, verify-anchors, verify-candidate, audit, synthetic stock
    accept/     COW equivalence harness generator
    release/    release manifest loader, artifact/runtime inventory pin verify
    util/       path guards
    build/      runtime asset copy
    cli.ts
  runtime/
    snippets/   main-loader.ts, renderer-loader.ts (TS → dist/runtime/snippets/*.js)
    modules/    _proto-scan, warn-off, compile-dedupe, freeze-guard, read-probe,
                cache-uptodate, log-method-filters, startup-cache (TS CJS → dist/runtime/modules/*.js)
    manifest.json
    types.d.ts  ambient PatchmodApi
  specs/        catalog đã port: 18 root spec + 11 trials + 11 superseded + aux + loader.spec.json
  test/         archive/specs/CLI/loader harness + differential oracle + stock optional integration
  dist/         generated JS (ignored; dist/runtime = layout để sync)
```

- Codec: parse/repack byte-identical, integrity SHA256 4 MiB chỉ cho leaf thay thế.
- Spec: `chunk:<id>`, `name:<prefix>`, literal path; anchor count; `replace_file` SHA-256 pin; cumulative order; signature registry + dupscan allowlist gates.
- Loader: snippet/module TS build riêng (`tsconfig.runtime.json`, `tsconfig.modules.json`); manifest + sync + gen-spec + verify-anchors + verify-candidate + module audit; CLI `loader gen-spec|sync|verify-anchors|build|verify-candidate|audit`.
- CLI: `list`, `extract`, `verify`, `build` (kèm `--strict-anchors`, `--strict-dupes`, `--strict-signatures`), `specs list|validate|audit|stage`, `loader ...`.
- Gate hiện tại: `npm run check` 102/102 pass với stock+oracle (clone sạch: 90 pass / 12 skip / 0 fail); prettier root sạch; stock 630 leaf repack byte-identical; B1 candidate 19/19 check pass; B2 module audit 24/24 check pass; active-set candidate `a10fa55c…` 11 leaf patched, `node --check` 11/11, 0 strict-gate problem; B4 lab 10/10 test + pinned instrumentation output validate; synthetic stock catalog build/replay + COW + 24 old harness oracle pass; release manifest/runtime-inventory pin tests + deterministic ASAR mutation corpus pass.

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

### B2 — Module runtime còn lại + spec port + gates (hoàn tất, E-TB-003)

- [x] Port 7 module runtime còn lại (`_proto-scan`, `log-method-filters`, `cache-uptodate`, `freeze-guard`, `read-probe`, `startup-cache`, `compile-dedupe`) sang TS; cập nhật `runtime/manifest.json` đủ 7 module + contexts/options (`compile-dedupe` hostModuleId 87188, `cache-uptodate` 80115, `log-method-filters` 93161); `read-probe` giữ dormant/opt-in bằng sentinel như cũ.
- [x] Harness đơn vị trên built JS (`test/loader/modules.test.ts`, 7 test) + differential oracle với JS cũ (`test/loader/differential.test.ts`, 8 module; skip nếu thiếu oracle ngoài repo).
- [x] Port catalog spec cũ vào `asar/specs/` (18 root spec + 11 trials + 11 superseded + 4 aux); regenerate `loader.spec.json` từ TS snippets; `specs validate` OK (18 spec).
- [x] `specs stage` catalog ra staging; `specs audit --stock --specs` trên stock `50f8678c`: 24 selected / 5 skipped, audit problems 0 — anchor 24 short allowlisted/0 unallowlisted; dupscan 18 duplicate-found-unpatched / 28 uncovered / 28 allowlisted / 0 unallowlisted; signatures 26 hit / 0 missing / 0 stale.
- [x] `loader audit --stock --runtime --specs`: 24/24 check pass (module files, helper, moduleId hints, DI container/token/factory, token name, loader dispositions + markers).
- [x] CLI gates: `build --strict-dupes/--strict-signatures/--strict-anchors`; test CLI stage/audit/build gates trên catalog synthetic (`test/specsCli.test.ts`, `test/loader/audit.test.ts`).
- [x] Active set build trên stock copy với cả 3 strict gate: candidate `a10fa55cf0d20dc542f3350a27e384c3d39b2a4919a49d5ab3ec093e0c7191c6`, 71.811.697 bytes (delta +60.162), 630 leaf, 11 leaf patched, `node --check` 11/11 pass, reparse 0 mismatch; `loader sync` dry-run plan 9 file (manifest + 7 module + `_proto-scan`).
- [x] Live Studio hash sau B2 không đổi (app.asar + EditorApp/GameApp.wasm).
- Gate: `npm run check` 72/72 test pass + typecheck sạch; active set build + strict gates pass; spec không áp nhầm; live untouched.

### B2.1 — Thử nghiệm cải tiến có kiểm soát (E-TB-005)

- [x] `freeze-guard`: negative cache LRU touch trên hit (hot path polled liên tục sống lâu hơn khi chạm cap 1024) — test eviction mới pass.
- [x] `startup-cache`: thay count-only clear bằng LRU bounded cả entry count (mặc định 4096) và total bytes (mặc định 64 MiB, override qua manifest options `maxBytes`/`maxEntries`); hit refresh thứ tự; test eviction theo entry/bytes pass.
- [x] Differential parity giữ nguyên ở các scenario thường (capacity-only divergence có chủ đích, có test riêng); `npm run check` 74/74 pass tại thời điểm B2.1 (hiện 76/76 sau audit); `loader audit` 24/24 pass lại.
- Chỉ giữ thay đổi khi pass test; ghi evidence trước khi commit.

### B3 — Publish package runtime gate

- Chỉ mở Publish khi có ADR + gate runtime đầy đủ; mặc định compiler Publish vẫn stock direct.
- Không thuộc B0/B1.

### B4 — WASM lab (hoàn tất phần binary-level, E-TB-004)

- [x] Port 4 tool cũ sang TypeScript trong `lab/wasm/`: `instrument` (editor/game), `inspectHud`, `benchmarkAssetIO`; package/lock/test riêng, `npm run check` 10/10 pass.
- [x] Hash-pin EditorApp `8e069aa3…` / GameApp `b2ef54b7…`; verify trước khi instrument.
- [x] Chạy instrumentation trên bản pinned (read-only input, output ngoài Git): Editor 49.831.891 bytes `e01be71c…`; Game 122.464.083 bytes `5dd66651…`; output validate bằng `WebAssembly.Module`, export prefix giữ nguyên.
- [x] `inspect-hud` decode `createWidget` (id 152686) 20 direct-call edges; benchmark helpers có unit test, end-to-end cần fixture project + PVRTexTool.
- WABT/REA chỉ lab; không dependency production. **Blocker:** WABT chưa có nên chưa decompile/audit WASM bằng REA; binary instrumentation không cần WABT.
- Gate: chạy trên copy, không ghi live; hash live sau B4 không đổi.

### B5 - Devtools (deferred theo D-011)

- `fc-format`/`fclint`/extension giữ nguyên tại `PlantsVsZombiesFCC/tools/fc-format` theo quyết định D-011 cho tới khi compiler có parser/CST ổn định; khi đó hợp nhất grammar/dialect và port sang `devtools/`, dùng corpus đóng 10% edge case.
- Không chặn B0-B4; chưa bắt đầu trong đợt này.

### Audit install/build/test so với bản gốc (E-TB-006)

- [x] Clean install thật trong bản copy không có `node_modules`/`dist`: `npm ci && npm run check`. `asar`: 65 pass / 11 skip / 0 fail (11 test stock+differential tự skip vì không có artifact ngoài Git); `lab/wasm`: 10/10 pass.
- [x] Trong worktree đủ stock copy + oracle + staged specs: `asar` 76/76 pass, differential oracle 8/8, typecheck sạch; `lab/wasm` 10/10 pass.
- [x] Root prettier: 21 file Track B lệch format đã sửa; `prettier --check` toàn bộ path Track B sạch (trước đó root CI `format:check` sẽ fail).
- [x] Bổ sung 2 test archive port coverage từ Go `asar_test.go`: zero-size leaf share offset và reject truncated/gapped archive.
- [x] README `asar/` + `lab/wasm/` bổ sung quickstart install/build/check, env test đầy đủ (`FC_TRACK_B_STOCK`, `FC_TRACK_B_STAGED_SPECS`, `FC_PATCHER_ORACLE_MODULES`), full pipeline command và ghi rõ output ngoài live.
- [x] Đối chiếu oracle cũ: dựng layout tạm ngoài Git với old harnesses/runtime/specs/tools + trial-extended candidate build bằng TS CLI (toàn bộ root + trials): **24/24 harness cũ pass**. Active-set candidate chỉ pass 20/24 vì 4 harness cần trial spec vắng trong active (`r16_u4`, `rg_runtime`, `trial_atlas_sub`, `ui_yield`), không phải regression. Đã tự động hóa thành acceptance test (E-TB-007).
- [x] Gap test/tooling + CLI đã xử lý ở E-TB-007; release manifest/runtime-inventory + mutation test ở E-TB-008; còn lại: Go benchmark/coverage-guided fuzz (`fuzz_bench_test.go`, `dupscan_bench_test.go`) và nối `npm --prefix asar run check` + `lab/wasm` vào `crafttool verify`/root CI (Track B không sở hữu `tools/`/`.github/`) — đã ghi handoff ở E-TB-008.
- [ ] Ngoài phạm vi đợt này: B3 publish runtime gate (chưa mở), B4 WABT decompile + benchmark E2E fixture/PVRTexTool, B5 devtools (deferred D-011), live Studio trial (chỉ làm trên copy khi được duyệt).

### Port test/tooling + CLI parity (E-TB-007)

- [x] Port `GenerateSyntheticStock` sang TS `asar/src/loader/synthetic.ts` + export loader; 6 test trong `test/loader/synthetic.test.ts`: build/apply, reject `replace_file`, resolve `chunk:`/`name:`/literal, chained finds, active selection, và full catalog active set build + replay trên synthetic stock.
- [x] Port COW equivalence harness `accept/cow.go` sang TS `asar/src/accept/cow.ts` (`extractCowFn`, `generateCowTest`) + unit tests `test/accept/cow.test.ts`; thêm CLI `accept cow-test --chunk <file> --out <file>`.
- [x] `test/stockAcceptance.test.ts`: khi có stock copy, build trial-extended candidate (root + trials) bằng TS CLI, chạy COW test trên chunk `common~.*.js` (`COW TEST PASS` cả 5 case), rồi chạy 24 feature harness cũ (oracle JS) với runtime TS mới (`dist/runtime`) → **24/24 pass**; phần harness tự skip nếu thiếu oracle, COW vẫn chạy.
- [x] CLI parity: `build --base/--specs-dir` alias, `--dry-run` (không ghi output/extracted, output cũ nguyên vẹn), `--min-lit-len`, `--dup-max-chunks`, default stock discovery (`CRAFTLAND_STOCK_ASAR` → `CRAFTLAND_STUDIO_DIR\resources\app.asar.stock-50f8678c` / `app.asar`), chặn ghi đè stock/live; `loader gen-spec --loader-dir` + `--check` (stale exit 1, không ghi); alias `loader anchors`/`loader verify`; top-level `validate <specs-dir>`.
- [x] Test bổ sung: `test/cli.test.ts` (flags/alias/dry-run/default stock/guard/accept cow-test), `test/loader/cli.test.ts` (gen-spec check + alias), `test/loader/synthetic.test.ts`, `test/accept/cow.test.ts`, `test/stockAcceptance.test.ts`.
- [x] Gate: `npm run check` trong worktree đủ stock+oracle **88/88 pass**; clean clone **76 pass / 12 skip / 0 fail**; prettier check sạch; `lab/wasm` 10/10; live Studio hash không đổi.
- [x] Còn lại ngoài E-TB-007 (trừ root CI handoff) đã xử lý ở E-TB-008: release pin/runtime inventory verify + deterministic mutation test; root CI/`crafttool verify` đã ghi handoff command cho Track A/main.

### Release manifest + mutation test + handoff CI (E-TB-008)

- [x] `asar/src/release/manifest.ts` + export `src/index.ts`: port TS từ Go `internal/release/{release,runtime_test}.go` và phần verify của `internal/cli/verify_asar.go` — `loadManifest` (validate schema, giữ `raw`, legacy không có `runtime`), `compilerSha` (conflict parked/live), `sha256File`, `verifyArtifactPin`, `verifyCandidateArtifact` (version + pin `app_asar_candidate`), `inventoryRuntime` (regular file, posix sorted, bỏ root `DISABLE`, nested `DISABLE` là managed), `verifyRuntimeInventory`, `verifyManifestRuntimePin` (legacy trả `pinned: false` + inventory thực tế).
- [x] `asar/test/release.test.ts`: 11 test — inventory sort/hash/size/forward slash, tamper hash cùng size, size lệch, missing/extra, tóm tắt nhiều path (`+N more`), root vs nested `DISABLE`, load legacy/pinned + reject JSON/shape lỗi, compiler pin conflict, artifact sha/size/version, runtime pin/legacy, không mutate file manifest.
- [x] `asar/test/archiveMutation.test.ts`: deterministic seeded mutation corpus (3 seed cố định × 600 mutation, các mode truncate/delete/bit-flip/overwrite/header-size/header-JSON/insert/append) + mọi truncation của archive hợp lệ + fixed malformed seeds; bất biến: `parseAsar` chỉ reject bằng `AsarFormatError`, còn nếu parse được thì `extractBlobs → buildAsar → parseAsar → extractBlobs` phải lossless. Không cần coverage-guided fuzzer/Go bench.
- [x] Handoff CI ghi trong `asar/README.md` + mục 6 plan: Track A/main thêm `npm --prefix asar ci && npm --prefix asar run check` và `npm --prefix lab/wasm ci && npm --prefix lab/wasm run check` vào `crafttool verify`/workflow (Track B không sửa `tools/`/`.github/`); CI không có stock/oracle kỳ vọng asar 90 pass / 12 skip, lab/wasm 10/10.
- [x] Gate: worktree đủ stock+oracle **102/102 pass**, clean copy **90 pass / 12 skip / 0 fail**, `lab/wasm` 10/10, prettier root sạch, live Studio hash không đổi (E-TB-008).
- [ ] Còn lại ngoài E-TB-008: Go benchmark/coverage-guided fuzz (`fuzz_bench_test.go`, `dupscan_bench_test.go` — mutation test đã cover crash-safety); root CI wiring thực tế (chờ Track A/main); B3 publish runtime gate chưa mở; B4 WABT decompile + benchmark E2E fixture/PVRTexTool; B5 devtools deferred D-011; live Studio trial chưa làm.

## 6. Rủi ro / open questions

- **Signature/dupscan gates:** đã port TS + test, chạy trên stock thật với 0 problem; dùng `--strict-*` khi build production để fail-closed.
- **Loader live parity:** cần Studio đóng + user duyệt; B1/B2 đã chứng minh host + module + active candidate trên bản copy/harness, chưa sync vào live (`loader sync` mặc định dry-run và chặn live dir).
- **Module runtime:** đã port đủ 7 manifest module + helper `_proto-scan`; manifest `stockPackage` 1.20.4813431. `read-probe` vẫn dormant trừ khi có sentinel `read-probe.enabled`. Candidate active-set kèm loader host; external modules sync qua `loader sync --apply` (staging).
- **Spec anchors:** bản live 1.20 lệch anchor so với spec cũ; catalog staged trên stock `50f8678c` audit 0 problem. `R-tail-editor` INFO anchor không còn (0 hit) — chỉ INFO, không ảnh hưởng gate.
- **B4 blocker:** WABT chưa có trên máy nên chưa dịch/audit WASM bằng REA; ghi blocker khi làm B4.
- **ASAR numeric-like keys:** codec hiện dựa trên thứ tự key của JS object; stock hiện không có key số. Nếu gặp archive có key số, cần ordered JSON parser (ghi nhận, chưa cần).
- **Node/TS build:** `dist/` ignored; release phải build trước khi sync loader.
- **Tích hợp CI/verify (handoff):** unit TS đã có gate riêng (`npm run check`) và pass prettier, nhưng root `crafttool verify`/CI chưa gọi 2 unit này. Track A/main thêm các bước `npm --prefix asar ci`, `npm --prefix asar run check`, `npm --prefix lab/wasm ci`, `npm --prefix lab/wasm run check` (sau root `npm ci`); trên CI không có stock/oracle kỳ vọng asar 90 pass / 12 skip, lab/wasm 10/10. Track B không sửa `tools/`/`.github/`.
- **Release manifest:** helper TS nằm ở `asar/src/release/manifest.ts`, không sửa `release/` của repo (manifest thật do `crafttool`/R3-R4 sinh, hiện chưa có); helper chỉ load/verify schema + pin, không tự sinh manifest.
- **Test oracle ngoài repo:** `differential.test.ts` và phần feature harness trong `stockAcceptance.test.ts` dùng JS cũ ngoài repo làm oracle test/dev (tự skip nếu thiếu); production không import. Synthetic stock/COW/CLI/release/mutation là TS thuần.
- **Không sửa file Track A**; mọi thay đổi docs dùng chung do main session merge sau.
