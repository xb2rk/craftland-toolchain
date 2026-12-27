# Architecture — `compiler-v2` (WHY / HOW)

> Đây là đặc tả kiến trúc đích của đợt clean-room, không phải mô tả trạng thái hiện tại của code. Trạng thái thi công: [`.agents/plan/MASTER-PLAN-V2.md`](../.agents/plan/MASTER-PLAN-V2.md).

## 1. Vì sao đập đi xây lại thay vì vá V1

V1 (`compiler/`) đúng về hành vi nhưng representation sai ở bốn chỗ cấu trúc (đo trong `compiler-audit-a0.md`): CST hình ANTLR rò vào binder, diagnostics dạng chuỗi parse ngược bằng regex, tri thức đời compiler nằm rải trong Go const, và cùng một dữ liệu bị đọc/parse 2–4 lần trên đường cold. Vá từng hàm không xóa được bốn nguyên nhân đó; vì vậy `compiler-v2/` xây từ nền trắng, còn V1 chạy song song làm oracle/fallback cho tới cutover.

## 2. Pipeline một chiều

```text
Config (bất biến, chỉ điền ở adapter)
  └─ source.Manager ──► toolchain.Load ──► Generation (bất biến)
                                             │
   lexer ─► parser ─► ast ─► resolve ─► bind ─► ir ─► alloc(freeze) ─► emit ─► validate
   [thuần: không IO, không env, không goroutine nội bộ]        [compwire theo Generation]
```

- **Mỗi phase ăn kiểu có nghĩa của phase trước**, không phase nào đọc đĩa hay quay lại phase trước.
- **Single-read là invariant, không phải tối ưu cuối:** `source.Manager` đọc `Assets`/`EditorGen` đúng một lần/file; `toolchain.Load` stream hash exe + đọc mỗi `.fcc` một lần vào indexed slots rồi merge sort-path; mọi thứ còn lại sống trong `Generation`. Mục tiêu đo: ≥50% giảm so baseline `81.4 ms / 61.9 MB / 456k allocs` (E-052). Lý do: chi phí lặp lớn nhất của V1 không nằm ở thuật toán bind mà ở việc load lại cùng dữ liệu ở 6 điểm.
- **Parser thuần:** token có span → typed AST; cache parse nếu có chỉ là storage content-addressed _dưới_ parser, không rò lên trên. V1 đo L1 warm chậm hơn parse lại trên file nhỏ (0.689 ms vs 0.835 ms) → không đưa L1 vào v2 trừ khi có số chứng minh lợi ích trên file lớn.
- **Song song chỉ ở driver** theo file/stage độc lập, worker bounded, merge canonical; core không biết worker count. Mọi đường song song có test determinism 1/2/4/8 + `-race`.

## 3. Tri thức là data, thuật toán là Go

Mọi thứ thuộc một đời compiler — opcode, carrier pins, wire schema, roles, features, implicit enums — nằm trong `dialect.Descriptor` đã pin hash. Go code chỉ chứa thuật toán và encoder/decoder **theo tên khái niệm**. Thêm đời compiler = thêm data + fixture + parity gate, sửa 0 dòng switch rải rác. `implicit_enums.json` tách khỏi profile viết tay để có provenance/regenerate recipe.

`Generation` là **một object duy nhất** mang descriptor + toolchain snapshot + interner + codec; cấm nhồi attribute rời vào nhiều struct (nguyên nhân God-ctx của V1).

## 4. Cache bounded theo thiết kế

Xem `CONTRACTS.md` §CachePolicy và `.agents/memory/DEBT.md` DEBT-003. Nguyên tắc: một `BlobStore` duy nhất, một `CachePolicy` gộp mọi lớp (L1/L2/L3/logs), auto-prune async try-lock không block compile, LRU theo age thật (không ghi mtime trên hit), không `fsync` dữ liệu rebuildable, rotate log, xoá sạch namespace đời cũ khi bump version. Baseline phình: **1.8 GB / 23.774 file** → mục tiêu ≤ 1 GiB sau Phase 0.5.

## 5. DAG & archguard

`contract`, `config`, `diag`, `dialect` là leaf. `source`/`toolchain` là IO biên. `validate` không import `emit`/`bind`. `cmd`/`studiowrap` là nơi duy nhất đọc env/argv. Guard test khóa allowlist import, cấm `os.ReadFile`/`os.Getenv` trong core, cấm `map[string][]any`, cấm `O_APPEND` không rotate và `fsync` trong cache rebuildable. Nới guard phải sửa plan/ADR trước.

## 6. Vì sao tách I/O khỏi lõi giúp mở rộng sau này

Các package `lexer/parser/ast/resolve/ir/bind/alloc/emit` thuần (không IO, không goroutine nội bộ, biên serialize được) nên có thể trích hot spot sang Rust qua cgo hoặc subprocess giao thức versioned nếu profile tương lai bắt buộc — quyết định đó chỉ lấy bằng số đo, không tiền định.

## 7. External references

Không mò/đoán path: `AGENTS.md` → `.agents/REFERENCES.md` → `docs/REFERENCE-INDEX.json`.
