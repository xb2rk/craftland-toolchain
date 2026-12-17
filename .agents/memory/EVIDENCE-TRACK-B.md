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
