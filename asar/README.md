# asar

Unit TypeScript cho `app.asar` của Craftland Studio: đọc/ghép archive, patch spec, loader runtime, CLI và test.

- **Trạng thái:** B0 core + B1 loader host parity + B2 module runtime/spec catalog/gates + B2.1 cải tiến có kiểm soát + test/tooling port (synthetic stock, COW, feature harness oracle) + CLI parity + release manifest/runtime-inventory helper + deterministic mutation test hoàn tất trên stock live `50f8678c…`: 8 module runtime TS (+ differential oracle), `specs audit` 0 problem, `loader audit` 24/24 check, active-set candidate `a10fa55c…` 11 leaf patched + strict gates pass, `npm run check` 102/102 test khi có stock+oracle (clone sạch: 90 pass / 12 skip). `read-probe` vẫn dormant/opt-in bằng sentinel như cũ; `freeze-guard` dùng LRU negative cache, `startup-cache` dùng bounded LRU (4096 entry / 64 MiB mặc định, override qua manifest options `maxBytes`/`maxEntries`).
- **Stack:** Node >= 24, TypeScript 5.9, `node --test`; không dùng Go/Python/`@electron/asar` trong production.
- **Boundary:** không import compiler/wrapper/tools; stock `app.asar`/`gameview`/`editorview` chỉ đọc và patch, không rewrite.

## Layout

```text
asar/
├─ src/asar/        # archive reader/writer, integrity, text replacement
├─ src/specs/       # spec schema/load/select/apply, chunk resolver, anchor lint, signatures, dupscan, stage
├─ src/loader/      # manifest, anchor/gen-spec, sync, verify-anchors, verify-candidate, audit, synthetic stock
├─ src/accept/      # COW equivalence harness generator
├─ src/release/     # release manifest loader, artifact/runtime inventory pin verify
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

| Biến môi trường               | Mặc định                                                               | Dùng cho                                                              |
| ----------------------------- | ---------------------------------------------------------------------- | --------------------------------------------------------------------- |
| `FC_TRACK_B_STOCK`            | `..\evidence\track-b\stock\app-50f8678c.asar`                          | stock integration, loader/audit/CLI, COW + feature harness acceptance |
| `FC_TRACK_B_STAGED_SPECS`     | `..\evidence\track-b\work\_specs`                                      | loader audit với catalog staged                                       |
| `FC_PATCHER_ORACLE_MODULES`   | `C:\Users\N0BODY\Documents\Git\craftland-patcher\asar\runtime\modules` | differential oracle 8 module với JS cũ (chỉ test/dev)                 |
| `FC_PATCHER_ORACLE_HARNESSES` | suy ra từ oracle `asar/tests/harnesses`                                | 24 feature harness cũ chạy như oracle acceptance (chỉ test/dev)       |

Nếu thiếu stock/oracle, các test tương ứng **skip có chủ đích** (clone sạch: 90 pass / 12 skip / 0 fail). Khi có đủ stock copy + staged specs + oracle trên máy: **102/102 pass**, gồm release manifest/runtime-inventory pin tests, deterministic ASAR mutation corpus (không cần stock), synthetic catalog build/replay (không cần stock), COW equivalence test và 24 feature harness cũ chạy trên trial candidate với runtime TS mới. Không bao giờ trỏ test vào live Studio; luôn dùng bản copy ngoài Git.

## Lệnh

```powershell
cd asar
npm run check

# stock copy read-only ngoài Git
node dist/src/cli.js verify ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js list ..\evidence\track-b\stock\app-50f8678c.asar

# catalog + gates
node dist/src/cli.js specs validate specs
node dist/src/cli.js validate specs                # alias cũ
node dist/src/cli.js specs stage --specs specs --out ..\evidence\track-b\work\_specs
node dist/src/cli.js specs audit --stock <stock.asar> --specs <staging-specs-dir> [--only <id>...] [--exclude <id>...]

# build candidate (strict gate fail-closed cho production)
node dist/src/cli.js build --stock <stock.asar> --specs <staging-specs-dir> --out <candidate.asar> [--extracted-dir <dir>] [--strict-anchors --strict-dupes --strict-signatures]
# aliases/flag cũ: --base = --stock, --specs-dir = --specs; thêm --dry-run, --min-lit-len, --dup-max-chunks
# nếu bỏ --stock: tự tìm CRAFTLAND_STOCK_ASAR, rồi CRAFTLAND_STUDIO_DIR\resources\app.asar.stock-50f8678c / app.asar
node dist/src/cli.js build --specs <staging-specs-dir> --out <candidate.asar> --dry-run

# loader pipeline (alias cũ: --loader-dir = --runtime, verify-anchors|anchors, verify-candidate|verify)
node dist/src/cli.js loader gen-spec --runtime dist\runtime --out <loader.spec.json> [--check]
node dist/src/cli.js loader verify-anchors --stock <stock.asar> --spec <loader.spec.json>
node dist/src/cli.js loader audit --stock <stock.asar> --runtime dist\runtime [--specs <staging-specs-dir>]
node dist/src/cli.js loader build --stock <stock.asar> --spec <loader.spec.json> --out <loader-candidate.asar>
node dist/src/cli.js loader verify-candidate --stock <stock.asar> --candidate <loader-candidate.asar> --spec <loader.spec.json> --output-dir <dir> --report <report.json>
node dist/src/cli.js loader sync --source dist\runtime --dest <staging\_patchmods> [--apply]

# COW equivalence test generator từ chunk common~ đã patch
node dist/src/cli.js accept cow-test --chunk <extracted\js\common~.*.js> --out <cow-test.mjs>
```

### Release manifest / runtime inventory helper

`src/release/manifest.ts` là helper thuần TS cho schema `releases/<version>.json` (không sửa `release/` của repo; manifest thật do `crafttool`/R3-R4 sinh):

```ts
import {
  loadManifest,
  verifyCandidateArtifact,
  verifyManifestRuntimePin,
} from "./dist/src/release/manifest";

const manifest = loadManifest("release-manifest.json");
verifyCandidateArtifact(manifest, "candidate.asar", { expectedVersion: manifest.version });
const checked = verifyManifestRuntimePin("_patchmods-staging", manifest);
// checked.pinned === false nếu là legacy manifest không có mục runtime
```

- `loadManifest`: đọc/validate JSON; giữ `raw` cho field lạ; legacy manifest không có `runtime` vẫn load được (`runtime` là `undefined`).
- `inventoryRuntime`: walk đệ quy, chỉ regular file, path posix sorted, SHA-256 + size; bỏ qua `DISABLE` ở root, nhưng `modules/DISABLE` là managed payload.
- `verifyRuntimeInventory` / `verifyManifestRuntimePin`: fail nếu thiếu file, lệch SHA-256/size hoặc có file lạ; legacy manifest được coi là unpinned nhưng vẫn trả inventory thực tế. Manifest có `runtime: []` cũng xử lý như legacy (không có pin).
- `verifyArtifactPin` / `verifyCandidateArtifact`: kiểm SHA-256, size dương nếu có, version manifest và pin `artifacts.app_asar_candidate`; `compilerSha` phát hiện conflict giữa `fccompile_real` và `fccompile_real_live`.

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

- Root CI (`.github/workflows/verify.yml`) hiện mới chạy Go T1 + prettier của root; chưa chạy `asar`/`lab/wasm` unit checks. **Handoff cho Track A/main** (Track B không sở hữu `tools/` hay `.github/`): thêm các bước sau vào `crafttool verify` hoặc workflow, sau bước root `npm ci`:

  ```powershell
  npm --prefix asar ci
  npm --prefix asar run check
  npm --prefix lab/wasm ci
  npm --prefix lab/wasm run check
  ```

  Trên CI không có stock/oracle ngoài Git, kỳ vọng `asar` **90 pass / 12 skip / 0 fail** và `lab/wasm` **10/10 pass**; không trỏ test vào live Studio.

- Release manifest/runtime-inventory helper đã có TS + test trong `src/release/manifest.ts`; chưa có manifest thật trong repo vì `release/` (R3/R4) do `crafttool` sinh và không thuộc ownership Track B.
- Deterministic mutation test cho ASAR codec nằm ở `test/archiveMutation.test.ts` (seeded mutation + mọi truncation; không cần coverage-guided fuzzer). Chưa port Go benchmark (`BenchmarkParseFakeAsar`/`BenchmarkBuildFakeAsar`, `dupscan_bench_test.go`) trừ khi cần số liệu hiệu năng.
- B4 đã port sang `lab/wasm/`; blocker còn lại là WABT cho decompile/audit WASM bằng REA (binary instrumentation không cần WABT).
- B5 (`fc-format`/`fclint`/extension) deferred theo D-011 tới khi compiler có parser/CST ổn định.
- Test/tooling đã port: synthetic-stock generator/replay (`src/loader/synthetic.ts`), COW generator (`src/accept/cow.ts`), `stockAcceptance.test.ts` chạy COW + 24 feature harness cũ trên trial candidate khi có stock+oracle (oracle JS chỉ dùng test/dev, không vào production).
- Còn thiếu ngoài phạm vi đã làm: Go benchmark/coverage-guided fuzz (`fuzz_bench_test.go`, `dupscan_bench_test.go`), root CI/`crafttool verify` nối 2 unit TS (handoff ở trên); B3 publish gate chưa mở, B4 WABT + benchmark asset I/O E2E (thiếu fixture + PVRTexTool), B5 deferred, live Studio trial chưa làm (chỉ trên copy khi được duyệt).
