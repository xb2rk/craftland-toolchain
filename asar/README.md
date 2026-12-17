# asar

Unit TypeScript cho `app.asar` của Craftland Studio: đọc/ghép archive, patch spec, loader runtime, CLI và test.

- **Trạng thái:** B0 core hoàn tất — ASAR codec + spec engine + CLI đã chạy trên stock live `50f8678c…` (630 leaf, repack byte-identical); loader runtime là B1.
- **Stack:** Node >= 24, TypeScript 5.9, `node --test`; không dùng Go/Python/`@electron/asar` trong production.
- **Boundary:** không import compiler/wrapper/tools; stock `app.asar`/`gameview`/`editorview` chỉ đọc và patch, không rewrite.

## Layout

```text
asar/
├─ src/asar/      # archive reader/writer, integrity, text replacement
├─ src/specs/     # spec schema/load/select/apply, chunk resolver, anchor lint
├─ src/cli.ts     # list/extract/verify/build/specs
├─ test/          # unit + CLI + optional stock integration
└─ dist/          # generated JS (ignored)
```

## Lệnh

```powershell
cd asar
npm install
npm test

node dist/src/cli.js verify ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js list ..\evidence\track-b\stock\app-50f8678c.asar
node dist/src/cli.js build --stock <stock.asar> --specs <specs-dir> --out <candidate.asar>
```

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

- B1: loader snippet/module/manifest/sync + harness fail-safe.
- B2: port spec active set + signature/dupscan gates.
- B4: tool WASM profiling chuyển sang `lab/wasm/`.
