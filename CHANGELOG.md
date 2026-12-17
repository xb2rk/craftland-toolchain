# Changelog

Mọi thay đổi đáng chú ý được ghi ở đây. Định dạng tham khảo Keep a Changelog; version theo `VERSION`.

## [Unreleased] - 2026-12-17

### Added

- Khởi tạo repo `craftland-toolchain` (monorepo nhiều unit độc lập) thay cho `craftland-patcher` đã đóng băng.
- Bộ khung Go workspace: `compiler/` (module `craftland/compiler`) và `tools/` (module `craftland/tools`).
- CLI `crafttool` với `bootstrap`, `doctor`, `verify`, `version`; có unit test.
- Tooling gốc: `.gitattributes`, `.gitignore`, `.editorconfig`, prettier config/lock, `VERSION`, CI `verify.yml` (Windows).
- Bộ plan/memory/archived trong `.agents/`; `docs/README.md`; README cho từng unit.
- Tài liệu chi tiết: master plan, test plan, traceability, phase R0/R1, decisions, context, glossary, evidence, old-repo archive.
- **R1 Compiler Core + Contract + Dialect:** `PreparedInputs`/`BundleIdentity`/`VerifiedBundle`/`CompilerBackend` + proof canonical; snapshot loader/verify; `dialect` descriptor OB56/1.14.0 và bảng implicit enum offline; parser/index lexer + generated parser (grammar `cc12-antlr4.9.3`, bỏ `tokPos` toàn cục); symbolic HIR/bind, allocator tất định; emit assembly/graph/manifest, CLI `fcbackend`.
- Validator độc lập `compiler/internal/validate` với negative controls proof/identity/file/owner-PropID/event/return type/graph link/unknown wire/missing blob.
- Fixture/golden T1: `compiler/testdata/fixtures/{mini,invalid,enums}`, `compiler/testdata/golden/mini-synthetic.json`; parity T2 với stock OB56 cho mini và implicit enum; reject-parity fixture lỗi.
- Fuzz tests: `FuzzCompwire`, `FuzzLexerParser`, `FuzzEditorGenSymbolFingerprint`; guard test cấm dependency ngoài stdlib, wire codec trùng và profile trùng.

### Changed

- Chuyển định hướng từ "port 1:1" sang clean-room rewrite có oracle; chỉ giữ tương thích biên ngoài (Studio CLI/output/ASAR runtime).
- Tách trách nhiệm: compiler/cache/wrapper (Go), ASAR/devtools (Node/TS), lab (oracle/bench), release manifest pin chéo.
- Implicit element enum không còn spawn stock lúc runtime: lấy từ bảng offline trong `dialect/profiles.json`, fail-closed khi thiếu; parser dùng chung một `compwire` codec duy nhất.

### Notes

- `Publish` vẫn stock direct; emitter chỉ dùng Preview khi dialect/hợp đồng được chứng minh.
- Repo cũ `craftland-patcher` chỉ còn vai trò oracle/rollback.
