# HANDOFF — Phase 8R Increment 1: rule engine chung trong `contract`

> **SUPERSEDED (2026-12-29, Inc10):** tài liệu lịch sử tại điểm handoff Inc1
> (HEAD `48c143c`). Trạng thái hiện tại xem `docs/ROADMAP.md` Phase 8R và
> mục mới nhất trong `docs/PHASE8-CENSUS.md`; đừng chạy prompt mẫu dưới đây.

Dán nguyên văn prompt mẫu ở cuối file này vào session mới là đủ. File này + các engram
topic được liệt kê là toàn bộ ngữ cảnh cần thiết; không cần lịch sử chat.

## Trạng thái tại điểm handoff

- Branch: `refactor/v1`, HEAD `48c143c` ("phase8r: ID type decision — dialect.ID int64
  for domain, uint64 only at wire boundary"). Các commit sau Increment 0:
  `5f16311` (audit toàn cục + increment mở rộng + chính handoff này) và `48c143c`
  (quyết định kiểu ID — đọc mục "Quyết định kiểu ID" trong `docs/ROADMAP.md` Phase 8R
  trước khi đụng bất cứ thứ gì có chữ ID). Chưa push nếu bạn chưa push (kèm chunk
  `.engram/` đã export ở working tree) — kiểm tra `git status`/`git log --oneline -3`
  trước khi làm, và pull nếu đang ở máy khác.
- Increment 0 DONE: cả 6 project thật 0 diag/deterministic
  (`CRAFTLAND_PROJECTS_ROOT` đặt vào thư mục chứa 6 projects; máy công ty là
  `D:\Craftland Projects`). Baseline + truth tables: `docs/PHASE8-CENSUS.md`.
- Roadmap chuẩn: `docs/ROADMAP.md` mục **Phase 8R** (đã mở rộng tới increment 10 theo
  audit toàn cục `docs/RESPONSIBILITY-AUDIT-20261229.md` — đọc file audit đó trước khi
  code để hiểu vì sao increment 1 đứng đầu chuỗi).

## Mục tiêu của Increment 1 (đúng một việc)

Đưa cơ chế **một rule engine dùng chung** vào `compiler/internal/contract` và migrate
ba bảng sẵn có lên cơ chế đó — **thuần refactor, 0 đổi hành vi**:

1. `castRules` (`compiler/internal/sema/cast.go:128`) — class có sẵn `castRule{id, why, src, fn}`.
2. `memberRulesList` (`compiler/internal/sema/check_member.go:22`) — `memberRule{id, why, try}`;
   lưu ý hàm này build bảng **mỗi lần gọi** vì package var sẽ tạo init cycle qua `checkExpr`.
   Engine mới phải giải quyết được điểm này (hoặc giữ builder pattern sau cơ chế runner).
3. `attemptMatrix` (`compiler/internal/sema/resolve_attempts.go:23`) — Pattern G, lọc theo
   `ResolvePurpose` mỗi lần gọi qua `attemptsFor`.

Thiết kế engine (chốt trong thiết kế của increment này, không tự ý mở rộng):

- `contract.Rule{ID, Why, Source}` là metadata thuần; runner generic kiểu
  `contract.RunOrdered[T, R]` (hoặc hai biến thể `first-wins`/`first-accept` nếu một
  runner không chứa được cả hai ngữ nghĩa `handled` và `accepted` — nêu rõ trong code
  bằng tên hàm, không dùng cờ boolean mờ).
- Diagnostic vẫn mang rule ID như hiện tại (`CastResult.Rule`, message của member rules);
  **không đổi tên rule ID nào**, không đổi thứ tự row — thứ tự chính là ngữ nghĩa
  (V1 bindCast order / V1 bindExpectedType order / V1 attempts order).
- Fixture/test theo rule ID giữ nguyên tên và kỳ vọng.

## Ngoài phạm vi (không đụng trong increment này)

- Không đụng `assign.go`/`operators.go`/emit types resolution (đó là increment 2/5/6).
- Không thêm rule mới, không sửa ngữ nghĩa accept/reject nào. Nếu phát hiện row lệch
  semantics so với V1/stock trong lúc migrate: dừng lại, ghi vào
  `docs/PHASE8-CENSUS.md` mục chờ xử lý và báo cáo ở cuối phiên — không "tiện tay sửa".
- Không thêm package mới; engine nằm trong `contract` (package đã sở hữu `RuleID`/Bag).

## Các bước làm việc

1. Đọc: `AGENTS.md`, `docs/ROADMAP.md` (8R), `docs/RESPONSIBILITY-AUDIT-20261229.md`,
   ba file bảng ở trên, và engram topics `refactor-v1/restructure-roadmap`,
   `refactor-v1/rule-engine-probe`, `refactor-v1/increment0-closeout`.
2. `git branch --show-current` phải là `refactor/v1`;
   `CRAFTLAND_PROJECTS_ROOT='<đường dẫn 6 projects của máy>' go run ./tools/cmd/crafttool doctor`
   (thiếu biến này thì project refs skip — không kết luận môi trường).
3. Nêu rõ cổng nghiệm thu của increment (dòng dưới) trước khi code.
4. Implement engine + migrate 3 bảng; chạy `gofmt`.
5. Cổng nghiệm thu — tất cả phải xanh bằng lệnh thật, báo cáo bằng số:
   - `go test ./compiler/... -count=1` (kỳ vọng 17 package ok như baseline)
   - `go vet ./compiler/...`
   - Census hồi quy: `CRAFTLAND_PROJECTS_ROOT=... go test ./compiler/internal/session/ -run 'TestRealProjectCompile/(pvz|fishit)' -count=1 -v`
     kỳ vọng pvz 0 diag/331 bundleFiles, fishit 0 diag/537 bundleFiles, deterministic.
     (Baseline 6 project đầy đủ nằm trong `docs/PHASE8-CENSUS.md`; nếu nghi ngờ hồi quy,
     chạy đủ 6 project.)
   - Bench nhanh đối chiếu: `go test ./compiler/internal/emit/ -run '^$' -bench . -benchmem -benchtime 200ms`
     — `EmitPipeline` baseline Increment 0 ≈ 1.02 ms/op. Lệch >5% phải có lý do văn bản.
6. Nếu FEATURE-MATRIX cần ghi chú (row `governance-matrix` nếu archguard đụng tới cơ chế
   mới): sửa cùng commit kèm fixture. Không đổi status row nào trong increment này nếu
   không có fixture mới tương ứng.
7. Commit nhỏ một commit cho increment; message theo mẫu các commit trước
   (`phase8r inc1: ...`). Không tạo branch mới.
8. Lưu engram: topic `refactor-v1/rule-engine` (quyết định thiết kế runner + gotcha),
   và cập nhật `docs/ROADMAP.md` đánh dấu Increment 1 DONE kèm số cổng thật. Session
   summary chỉ khi đóng mốc này kèm quyết định chuyển sang Increment 2.

## Gotcha đã biết

- `memberRulesList` cố ý build mỗi lần gọi (init cycle qua checkExpr). Nếu engine dùng
  package-level table, phải chứng minh không cycle và census không đổi — ngược lại giữ
  builder, chỉ thay loop chạy bảng bằng runner.
- `attemptMatrix` được lọc theo purpose trong `attemptsFor` và tiêu thụ qua
  `resolveNamedByAttempts` với ngữ nghĩa found/ambiguous-stop khác cast/member.
  Đừng ép một runner duy nhất nếu ngữ nghĩa stop khác nhau; hai runner typed theo ngữ
  nghĩa (handled vs accepted) là chấp nhận được miễn cùng một `contract.Rule`.
- Cast rules: `CastResult.Rule` được test pin theo ID; đổi thứ tự rows trong lúc di
  chuyển là thay đổi hành vi — kiểm tra bằng `go test ./compiler/internal/sema/ -run TestCast`.

## Prompt mẫu cho session mới

```text
Đang ở branch refactor/v1 (craftland-toolchain), HEAD 48c143c. Đọc AGENTS.md,
docs/ROADMAP.md (Phase 8R + mục Quyết định kiểu ID), docs/RESPONSIBILITY-AUDIT-20261229.md,
docs/HANDOFF-INC1.md (đọc kỹ mục Ngoài phạm vi + Gotcha), và engram topics
refactor-v1/restructure-roadmap, refactor-v1/rule-engine-probe,
refactor-v1/increment0-closeout, refactor-v1/id-type-decision. Làm Phase 8R Increment 1: rule engine chung trong
contract + migrate castRules/memberRulesList/attemptMatrix (thuần refactor, 0 đổi
hành vi, giữ nguyên rule ID và thứ tự rows). Kiểm tra git branch/status + crafttool
doctor trước, nêu cổng nghiệm thu, fixture/test hiện có làm hồi quy (không bịa test
mới ngoài việc pin runner), chạy go test + vet + census pvz/fishit, cập nhật ROADMAP
DONE + matrix nếu đụng, lưu engram topic refactor-v1/rule-engine. Chỉ code trong
compiler/. Báo cáo bằng số liệu lệnh thật.
```
