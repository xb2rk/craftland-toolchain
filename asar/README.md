# asar

Unit TypeScript cho `app.asar` của Craftland Studio: đọc/ghép archive, patch spec, loader runtime, CLI và test.

- **Trạng thái:** B0 core hoàn tất; B1 loader host parity hoàn tất trên stock live `50f8678c…`: 4 anchor inject, candidate 19/19 check pass, 36/36 test. Module runtime mới port `warn-off`; 7 module còn lại thuộc B2.
- **Stack:** Node >= 24, TypeScript 5.9, `node --test`; không dùng Go/Python/`@electron/asar` trong production.
- **Boundary:** không import compiler/wrapper/tools; stock `app.asar`/`gameview`/`editorview` chỉ đọc và patch, không rewrite.

## Layout

```text
asar/
├─ src/asar/        # archive reader/writer, integrity, text replacement
├─ src/specs/       # spec schema/load/select/apply, chunk resolver, anchor lint
├─ src/loader/      # manifest, anchor/gen-spec, sync, verify-anchors, verify-candidate
├─ src/util/        # path guards (inside live install / output root)
├─ src/build/       # runtime asset copy (manifest.json → dist/runtime)
├─ runtime/         # TypeScript source cho thứ được inject/ship
│  ├─ snippets/     # main-loader.ts, renderer-loader.ts → dist/runtime/snippets/*.js
│  ├─ modules/      # patchmod modules (CommonJS export function(api))
│  ├─ manifest.json # patchmod manifest (modules + contexts)
│  └─ types.d.ts    # ambient PatchmodApi contract
├─ src/cli.ts       # list/extract/verify/build/specs/loader
├─ test/            # unit + CLI + loader harness + optional stock integration
└─ dist/            # generated JS (ignored; gồm dist/runtime layout để sync)
```

## Lệnh

```powershell
cd asar
npm install
npm test            # build (tooling + runtime snippets/modules) rồi node --test

node dist/src/cli.js verify ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js list ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js build --stock <stock.asar> --specs <specs-dir> --out <candidate.asar>

# loader pipeline (B1)
node dist/src/cli.js loader gen-spec --runtime dist\runtime --out <loader.spec.json>
node dist/src/cli.js loader verify-anchors --stock <stock.asar> --spec <loader.spec.json>
node dist/src/cli.js loader build --stock <stock.asar> --spec <loader.spec.json> --out <candidate.asar>
node dist/src/cli.js loader verify-candidate --stock <stock.asar> --candidate <candidate.asar> --spec <loader.spec.json> --output-dir <dir> --report <report.json>
node dist/src/cli.js loader sync --source dist\runtime --dest <staging\_patchmods> [--apply]
```

`loader build` chỉ nhận spec id `loader`, bắt buộc repack unchanged byte-identical, verify reparse đủ 630 leaf trước khi ghi atomic, và từ chối ghi vào live Studio dir.

`loader sync` mặc định dry-run (không ghi gì, kể cả thư mục đích); `--apply` mới copy + SHA-256 verify; file lạ trong đích được preserve, không xoá. Exit code: 2 = usage/validation, 1 = verify fail.

`build` mặc định:

1. Parse stock và bắt buộc repack unchanged byte-identical.
2. Chọn spec theo `--only`/`--exclude`, nếu không có thì dùng `active.json`.
3. Refuse spec trong deny-list ADR-004 trừ khi `--allow-rejected`.
4. Anchor lint (warn mặc định, `--strict-anchors` để fail).
5. Apply cumulative, ghi integrity chỉ cho leaf thay thế.
6. `node --check` các leaf JS đã patch (trừ `--no-syntax-check`).
7. Ghi atomic + extract patched leaves.

## Nguyên tắc

- Repack unchanged phải byte-identical với stock; sai thì dừng, không bỏ self-test.
- `replace_file` phải khớp SHA-256 pin.
- `chunk:<id>` resolve từ webpack runtime map; `name:<prefix>` resolve unique entry chunk; còn lại literal path.
- Không đưa `app.asar`, binary hoặc artifact lớn vào Git.
- Không revive cache-server variants nếu chưa có ADR/evidence mới.

## Tiếp theo

- B2: port 7 module runtime còn lại + harness đơn vị; port spec active set + signature/dupscan gates.
- B4: tool WASM profiling chuyển sang `lab/wasm/`.
