# Phase R1 — Compiler Core + Contract + Dialect

- **Trạng thái:** Next (chưa bắt đầu code)
- **Phụ thuộc:** R0 xanh
- **Mục tiêu:** một vertical slice compiler chạy end-to-end từ `PreparedInputs` nhỏ → `VerifiedBundle`, tất định, có validator độc lập và parity canonical với stock trên fixture mini. Chưa cần cache bền vững hay wrapper thật.

## Phạm vi công việc

1. **Contract & snapshot**
   - Hiện thực `PreparedInputs`, `BundleIdentity`, `VerifiedBundle`, `CompilerBackend` trong `compiler/internal/contract`.
   - Hàm hash canonical (sort key, không map order); test field nào vào identity.
   - Snapshot loader từ thư mục project mini + manifest; normalize path.
2. **Dialect & compwire**
   - `dialect`: descriptor OB56/1.14.0 tối thiểu; load/validate; implicit enum table cho fixture; fail-closed descriptor thiếu.
   - `compwire`: một codec duy nhất + test roundtrip/fuzz; không tạo wire thứ hai trong `lab`/package khác.
3. **Parser/index**
   - Đưa/tái cấu trúc lexer + generated parser (từ lab hoặc regenerate) vào `compiler/internal/compiler/{lexer,parser}` với grammar version.
   - `index`: declaration index sort hoàn toàn; test import/decorator/alias.
4. **Bind/IR symbolic**
   - `bind` resolve symbol thành `SymbolRef` (module + declaration + vị trí), chưa cấp ID số.
   - `ir`: typed HIR đủ cho fixture mini (type/graph/assembly/event/property/enum/tuple...).
5. **Allocator tất định**
   - `alloc`: thứ tự toàn cục cố định cho TypeID/PropID/EventID/GraphID + SlotPlan; test map order independence.
6. **Emit + bundle**
   - `emit`: sinh output canonical cho fixture mini (assembly/graph/manifest/wire).
   - `bundle`: đóng gói `VerifiedBundle` + binding evidence + digest.
7. **Validator độc lập**
   - `validate`: đọc lại output/manifest/binding, không import emit; negative controls: owner/PropID, event edge, type/signature, proof/identity.
8. **Differential harness khung + T1**
   - `lab/oracle` hoặc `tools` subcommand khung để chạy stock vs emitter trên fixture; fixture nhỏ + golden canonical.
   - `go test`/fuzz targets: lexer/parser, compwire, snapshot; determinism 1/2/4 worker (khi bật parallel).

## Gate R1

- [ ] `crafttool verify` xanh (T1).
- [ ] 1 project mini compile end-to-end → `VerifiedBundle` hợp lệ.
- [ ] Canonical parity với stock trên toàn bộ fixture mini (graph/assembly/manifest/owner-PropID/operand).
- [ ] Reject parity trên fixture lỗi; validator độc lập fail các negative control.
- [ ] Test chứng minh emitter/compiler không spawn stock lúc runtime (`elementprobe` không tồn tại trên đường production).
- [ ] 1/2/4 worker ra output byte-identical (nếu đã bật parse song song; nếu chưa, test chứng minh hiện single-thread và để R2).
- [ ] Không thêm Go dependency ngoài stdlib; không có wire/profile trùng.

## Không làm trong R1

- Cache bền vững/coordinator (R2).
- Wrapper process thật (R2).
- Cutover/Studio (R3).
- ASAR/loader (Track B).
