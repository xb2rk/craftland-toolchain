# asar

Unit TypeScript cho `app.asar` của Craftland Studio: đọc/ghép archive, patch spec, loader runtime, CLI và test.

- **Trạng thái:** B0 core + B1 loader host parity + B2 module runtime/spec catalog/gates + B2.1 cải tiến có kiểm soát hoàn tất trên stock live `50f8678c…`: 8 module runtime TS (+ differential oracle), `specs audit` 0 problem, `loader audit` 24/24 check, active-set candidate `a10fa55c…` 11 leaf patched + strict gates pass, `npm run check` 76/76 test (clone sạch không có stock/oracle: 65 pass / 11 skip). `read-probe` vẫn dormant/opt-in bằng sentinel như cũ; `freeze-guard` dùng LRU negative cache, `startup-cache` dùng bounded LRU (4096 entry / 64 MiB mặc định, override qua manifest options `maxBytes`/`maxEntries`).
- **Stack:** Node >= 24, TypeScript 5.9, `node --test`; không dùng Go/Python/`@electron/asar` trong production.
- **Boundary:** không import compiler/wrapper/tools; stock `app.asar`/`gameview`/`editorview` chỉ đọc và patch, không rewrite.

## Layout

```text
asar/
├─ src/asar/        # archive reader/writer, integrity, text replacement
├─ src/specs/       # spec schema/load/select/apply, chunk resolver, anchor lint, signatures, dupscan, stage
├─ src/loader/      # manifest, anchor/gen-spec, sync, verify-anchors, verify-candidate, audit
├─ src/util/        # path guards (inside live install / output root)
├─ src/build/       # runtime asset copy (manifest.json → dist/runtime)
├─ runtime/         # TypeScript source cho thứ được inject/ship
│  ├─ snippets/     # main-loader.ts, renderer-loader.ts → dist/runtime/snippets/*.js
│  ├─ modules/      # _proto-scan + 7 patchmod modules (CommonJS export function(api))
│  ├─ manifest.json # patchmod manifest (modules + contexts/options)
│  └─ types.d.ts    # ambient PatchmodApi contract
├─ specs/           # catalog: 18 root spec + trials + superseded + aux + loader.spec.json
├─ src/cli.ts       # list/extract/verify/build/specs/loader
├─ test/            # unit + CLI + loader harness + differential oracle + optional stock integration
└─ dist/            # generated JS (ignored; gồm dist/runtime layout để sync)
```

## Cài đặt và build (từ clone sạch)

Yêu cầu: **Node >= 24** (đã kiểm với `24.22.3`), **npm 12.x** (đã kiểm với `12.0.2`). Unit này chỉ cần Node/TypeScript, không cần Go/Python/`@electron/asar`.

```powershell
cd asar
npm ci                # cài đúng lockfile (dùng npm install khi cập nhật dependency)
npm run typecheck     # tsc --noEmit cho tooling + runtime + modules
npm run build         # tsc 3 tsconfig + copy manifest/spec vào dist/
npm test              # build + node --test "dist/test/**/*.test.js"
npm run check         # typecheck + build + test (gate đầy đủ)
```

Output build: `dist/src/cli.js` (CLI), `dist/runtime/{manifest.json,snippets/*.js,modules/*.js}` (layout để `loader sync` / `loader gen-spec`). `dist/` và `node_modules/` là generated, không commit.

Formatting root CI dùng prettier của repo root (`cd ..; npm ci; npm run format:check`); mọi file TS/JSON/MD của unit phải qua prettier.

### Test đầy đủ (gồm stock thật + differential oracle)

Mặc định test tự tìm các artifact ngoài Git này:

| Biến môi trường             | Mặc định                                                               | Dùng cho                                              |
| --------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------- |
| `FC_TRACK_B_STOCK`          | `..\evidence\track-b\stock\app-50f8678c.asar`                          | stock integration, loader/audit/CLI end-to-end        |
| `FC_TRACK_B_STAGED_SPECS`   | `..\evidence\track-b\work\_specs`                                      | loader audit với catalog staged                       |
| `FC_PATCHER_ORACLE_MODULES` | `C:\Users\N0BODY\Documents\Git\craftland-patcher\asar\runtime\modules` | differential oracle 8 module với JS cũ (chỉ test/dev) |

Nếu thiếu stock/oracle, các test tương ứng **skip có chủ đích** (clone sạch: 65 pass / 11 skip / 0 fail). Khi có đủ stock copy + staged specs + oracle trên máy: **76/76 pass**. Không bao giờ trỏ test vào live Studio; luôn dùng bản copy ngoài Git.

## Lệnh

```powershell
cd asar
npm run check

# stock copy read-only ngoài Git
node dist/src/cli.js verify ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js list ..\evidence\track-b\stock\app-50f8678c.asar

# catalog + gates
node dist/src/cli.js specs validate specs
node dist/src/cli.js specs stage --specs specs --out ..\evidence\track-b\work\_specs
node dist/src/cli.js specs audit --stock <stock.asar> --specs <staging-specs-dir> [--only <id>...] [--exclude <id>...]

# build candidate (strict gate fail-closed cho production)
node dist/src/cli.js build --stock <stock.asar> --specs <staging-specs-dir> --out <candidate.asar> [--extracted-dir <dir>] [--strict-anchors --strict-dupes --strict-signatures]

# loader pipeline
node dist/src/cli.js loader gen-spec --runtime dist\runtime --out <loader.spec.json>
node dist/src/cli.js loader verify-anchors --stock <stock.asar> --spec <loader.spec.json>
node dist/src/cli.js loader audit --stock <stock.asar> --runtime dist\runtime [--specs <staging-specs-dir>]
node dist/src/cli.js loader build --stock <stock.asar> --spec <loader.spec.json> --out <loader-candidate.asar>
node dist/src/cli.js loader verify-candidate --stock <stock.asar> --candidate <loader-candidate.asar> --spec <loader.spec.json> --output-dir <dir> --report <report.json>
node dist/src/cli.js loader sync --source dist\runtime --dest <staging\_patchmods> [--apply]
```

`specs stage` copy catalog (root + `trials/`) và validate `loader.spec.json` + `active.json`; `specs audit` chạy anchor lint, dupscan allowlist, signature dispositions và in `audit problems: N` (exit 0 khi 0). `loader audit` kiểm tra module files, helper, moduleId hints, DI token bindings và loader dispositions/markers trên stock thật.

`loader build` chỉ nhận spec id `loader`, bắt buộc repack unchanged byte-identical, verify reparse đủ 630 leaf trước khi ghi atomic, và từ chối ghi vào live Studio dir.

`loader sync` mặc định dry-run (không ghi gì, kể cả thư mục đích); `--apply` mới copy + SHA-256 verify; file lạ trong đích được preserve, không xoá. Exit code: 2 = usage/validation, 1 = verify fail.

Tất cả output build/sync phải trỏ ra ngoài live Studio (staging/`evidence/track-b/work`). Không chạy `--apply` vào live khi chưa có duyệt riêng.

`build` mặc định:

1. Parse stock và bắt buộc repack unchanged byte-identical.
2. Chọn spec theo `--only`/`--exclude`, nếu không có thì dùng `active.json`.
3. Refuse spec trong deny-list ADR-004 trừ khi `--allow-rejected`.
4. Anchor lint (warn mặc định, `--strict-anchors` để fail).
5. Dupscan gate + signature dispositions (warn mặc định; `--strict-dupes`/`--strict-signatures` để fail).
6. Apply cumulative, ghi integrity chỉ cho leaf thay thế.
7. `node --check` các leaf JS đã patch (trừ `--no-syntax-check`).
8. Ghi atomic + extract patched leaves.

## Nguyên tắc

- Repack unchanged phải byte-identical với stock; sai thì dừng, không bỏ self-test.
- `replace_file` phải khớp SHA-256 pin.
- `chunk:<id>` resolve từ webpack runtime map; `name:<prefix>` resolve unique entry chunk; còn lại literal path.
- Không đưa `app.asar`, binary hoặc artifact lớn vào Git.
- Không revive cache-server variants nếu chưa có ADR/evidence mới.

## Tích hợp / khoảng trống đã biết

- Root CI (`.github/workflows/verify.yml`) hiện mới chạy Go T1 + prettier của root; chưa chạy `npm --prefix asar run check` hay `lab/wasm`. Cần Track A/main nối các unit TS vào `crafttool verify`/CI (Track B không sở hữu `tools/` hay `.github/`).
- B4 đã port sang `lab/wasm/`; blocker còn lại là WABT cho decompile/audit WASM bằng REA (binary instrumentation không cần WABT).
- B5 (`fc-format`/`fclint`/extension) deferred theo D-011 tới khi compiler có parser/CST ổn định.
- Các feature harness cũ (24 file) và COW/synthetic-stock replay chưa port thành test TS trong unit này; đã chạy đối chiếu ad-hoc trên trial candidate nhưng chưa nằm trong `npm run check` (xem `.agents/plan/PHASE-5-TRACK-B.md`).
