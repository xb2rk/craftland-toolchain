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

### Changed

- Chuyển định hướng từ "port 1:1" sang clean-room rewrite có oracle; chỉ giữ tương thích biên ngoài (Studio CLI/output/ASAR runtime).
- Tách trách nhiệm: compiler/cache/wrapper (Go), ASAR/devtools (Node/TS), lab (oracle/bench), release manifest pin chéo.

### Notes

- `Publish` vẫn stock direct; emitter chỉ dùng Preview khi dialect/hợp đồng được chứng minh.
- Repo cũ `craftland-patcher` chỉ còn vai trò oracle/rollback.
