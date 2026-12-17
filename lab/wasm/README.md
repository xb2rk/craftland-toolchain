# lab/wasm

Thí nghiệm WASM read-only cho Track B: profiling `EditorApp.wasm` / `GameApp.wasm`, đối chiếu số đo UI/GC/heap.

- **Trạng thái:** B0 inventory; chưa port tool.
- **Nguồn cũ:** `asar/tools/inspect_hud_wasm.js`, `profile_editor_wasm.js`, `profile_game_wasm.js`, `benchmark_asset_io.cjs`.
- **Hash stock hiện tại:**
  - `EditorApp.wasm` `8e069aa3b6be5f35ebbd8e3794cee11ccbc22c980707da737def195d97fd2758`
  - `GameApp.wasm` `b2ef54b75b61bfa57202c9bada33429f35bf3935baa4ee54bd51aea745c089b9`
- **Nguyên tắc:** chỉ chạy trên bản copy; không ghi live; không thêm WABT/dependency production khi chưa có ADR; kết quả/log ngoài Git (`evidence/track-b/`).
- **Gate:** tool chạy được trên copy, hash verify trước/sau, ghi rõ giới hạn (WASM instrumentation chỉ lab).
