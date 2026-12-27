# Phase 0 — Bootstrap, Branch Hygiene & Baseline

> **Trạng thái: DONE (2026-12-26).** Bằng chứng: `.agents/memory/EVIDENCE.md` E-052.

**Goal:** Tách sạch nhánh/archive, khôi phục tree build được, ghi baseline parity/bench/cache trước khi xây `compiler-v2`.

## Đã thực thi

- [x] Backup 10 file untracked dang dở của đợt VNEXT Phase 1 sang `C:\Users\N0BODY\AppData\Local\Temp\opencode\vnest-phase1-leftovers\`; `.gitignore` += `asar/dist/`, `.cgcignore`.
- [x] `git branch -m feat/compiler-v2 archived/compiler2-2026-12`; `git switch -c feat/compiler-v2 main`.
- [x] `npm --prefix asar/v2 ci && npm --prefix asar/v2 run build`; `crafttool bootstrap` + `crafttool verify` OK.
- [x] Đo baseline hermetic, pinned, parity, cache (chi tiết E-052).
- [ ] **Còn lại (chờ auth GitHub):** `git push -u origin archived/compiler2-2026-12 && git push origin --delete feat/compiler-v2`. Remote `origin/feat/compiler-v2` vẫn trỏ `e677ea5` cho tới khi đẩy xong.

## Gate

`crafttool verify` OK; `go test ./compiler/... -count=1` PASS; không còn file untracked broken trong compiler; baseline ghi trong `.agents/memory/EVIDENCE.md`.
