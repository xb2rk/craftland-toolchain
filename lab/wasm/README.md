# lab/wasm

Thí nghiệm WASM read-only cho Track B: instrumentation/profiling `EditorApp.wasm` / `GameApp.wasm`, decode direct-call HUD và benchmark asset I/O.

- **Trạng thái:** B4 port xong 4 tool sang TypeScript (`npm run check` 10/10 test); đã chạy instrumentation trên bản pinned `EditorApp`/`GameApp`, output chỉ ghi ngoài Git (`evidence/track-b/work/wasm/`).
- **Nguồn cũ:** `asar/tools/{profile_editor_wasm,profile_game_wasm,inspect_hud_wasm}.js`, `benchmark_asset_io.cjs`.
- **Hash stock hiện tại:**
  - `EditorApp.wasm` `8e069aa3b6be5f35ebbd8e3794cee11ccbc22c980707da737def195d97fd2758` (49.831.350 bytes)
  - `GameApp.wasm` `b2ef54b75b61bfa57202c9bada33429f35bf3935baa4ee54bd51aea745c089b9` (122.463.715 bytes)
- **Nguyên tắc:** chỉ đọc input từ live/copy; output ghi ngoài live; không thêm WABT/dependency production khi chưa có ADR; kết quả/log ngoài Git (`evidence/track-b/`).
- **Gate:** tool chạy được trên bản pinned, hash verify trước/sau, module output validate bằng `WebAssembly.Module`, ghi rõ giới hạn (instrumentation chỉ lab).

## Layout

```text
lab/wasm/
├─ src/wasm.ts             # LEB128/reader/section helpers + SHA-256
├─ src/instrument.ts       # port profile_editor_wasm + profile_game_wasm
├─ src/inspectHud.ts       # port inspect_hud_wasm (direct calls only)
├─ src/benchmarkAssetIO.ts # port benchmark_asset_io (texture/atlas fixture runner)
├─ src/cli.ts              # hash/profile-editor/profile-game/inspect-hud
├─ test/                   # synthetic wasm + benchmark helper fixtures
└─ dist/                   # generated JS (ignored)
```

## Lệnh

```powershell
cd lab\wasm
npm install
npm run check

node dist\src\cli.js hash --input <wasm>
node dist\src\cli.js profile-editor --input <EditorApp.wasm> --out <out.wasm>
node dist\src\cli.js profile-game --input <GameApp.wasm> --out <out.wasm>
node dist\src\cli.js inspect-hud --input <GameApp.wasm> --symbols <GameApp.symbols.json> --select 152686
node dist\src\benchmarkAssetIO.js <benchmark-config.json>
```

`profile-editor`/`profile-game` kiểm tra SHA-256 pinned trước khi sửa; function gốc giữ index/signature, body instrumented nằm ở tail; output được `WebAssembly.Module` validate và so export prefix với bản gốc. `inspect-hud` chỉ decode direct call, gặp opcode lạ thì dừng thay vì scan byte mù.

## Kết quả B4 (2026-12-18)

- Editor: input 49.831.350 bytes → output 49.831.891 bytes, sha256 `e01be71c40f609740db9b78f155f846e8cc19dea2c9c6b4d856f5f76543b9204`; 537 import, 549 export, 11 metric `fc_*` (`fc_active`, `fc_ms/fc_n` cho scene/localPosition/localEuler/localScale/userData).
- Game: input 122.463.715 bytes → output 122.464.083 bytes, sha256 `5dd66651eb3b1517170bc8e5acc927da5385c097a32d2ba8992785bb94e36ce6`; 652 import, 1138 export, 8 metric `fc_*` (`createWidget` + total/self/first/last/peak).
- `inspect-hud` `createWidget` (id 152686, body 427 bytes) decode 20 direct-call edges, gồm `il2cpp_codegen_initialize_runtime` ×7, `UGCRuntime_InstantiateEntity`, `UGCHudPrefabMgr_GetHudWidgetID`, `Dictionary_2_set_Item` ×2.
- `benchmarkAssetIO` helpers đã có unit test (renderer method extraction, PVR triple scan, atlas page scan); chưa chạy end-to-end vì cần project fixture + `PVRTexToolCLI*.exe` thật.
- **Blocker còn lại:** WABT chưa có trên máy nên chưa dùng REA/Ghidra để decompile WASM; các tool binary-level ở trên không phụ thuộc WABT.
