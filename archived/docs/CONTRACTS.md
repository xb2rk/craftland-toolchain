# Contracts — WHY / HOW

## 1. Nguyên tắc: typed thay vì stringly

V1 rải `map[string][]any`, `map[int][]any`, diagnostics chuỗi + regex parse ngược, `TypeText` suy nghĩa và so sánh `Kind == "graph"` ở 24 chỗ. Hệ quả: mỗi luật ABI mới phải sửa nhiều nơi, lỗi sai kiểu chỉ lộ khi chạy, và không assert được span/code có cấu trúc.

`compiler-v2` đặt tên cho **mọi khái niệm** (`FileID`, `SymbolID`, `CarrierID`, `Opcode`, `FieldNo`, `Phase`, `DiagCode`, `Span`) và dùng **field có nghĩa** thay map đa chiều. Wire là `WireMessage{Schema SchemaID; Fields []Field}` với `FieldValue` sealed (concrete: `IntVal`, `FloatVal`, `StrVal`, `BytesVal`, `MsgVal`, `ListVal`), sắp theo `FieldNo`, giữ unknown field nguyên văn để roundtrip với stock không mất dữ liệu.

```go
type Diagnostic struct { Code DiagCode; Severity Severity; Phase Phase; Span Span; Message string }
type Generation struct { Desc Descriptor; Toolchain ToolchainSnapshot; Interner SymbolInterner; Codec WireCodec }
type CachePolicy struct { MaxBytes int64; MinFreeDisk int64; MaxAge time.Duration; RecentUseGrace time.Duration; LogMaxBytes int64; LogMaxFiles int; PruneAsync bool }
```

## 2. Identity & proof

Identity là canonical binary encoding **length-prefixed, domain-separated** của toàn bộ yếu tố ảnh hưởng output (sources, EditorGen semantic digest, toolchain hashes, descriptor/profile hash, producer/version, flags). Không dùng `json.Marshal` map hay `fmt.Sprintf` trên hot path: cùng input → cùng key, đổi từng field → key đổi, worker count/path tuyệt đối/timing không vào key. Proof là tập hash từng artifact, verify độc lập bởi `validate` trước khi cache L3 chấp nhận bundle.

## 3. External contract với Studio (bất biến)

| Mặt         | Hợp đồng                                                                                                                              |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Slot argv   | `fccompiler` nhận argv Studio (`-i/-o/-e/-s/-g/-bnd`); dev flags thắng argv0; flag/help/version lạ delegate stock nguyên văn          |
| Env `FCC_*` | Chỉ đọc ở `cmd/`/`studiowrap`, điền vào `Config` bất biến; `publish-route` gắn `FCC_BUILD_KIND=publish/build` từ `asar/v2`            |
| Output      | `.fccb` + graph blobs + `ScriptManifest.json` canonical-parity với stock; ID stock không tất định nên **không so byte**, so canonical |
| Route       | Publish/Build **luôn stock-direct**; mọi lỗi slot → fallback stock argv gốc (fail-closed)                                             |
| Cache       | `StringCollection.json` thuộc live editor, không bao giờ nằm trong bundle/cache                                                       |

## 4. CachePolicy (quota & maintenance)

`MaxBytes` là **ngân sách gộp** cho L1+L2+L3+logs, không riêng từng lớp (nếu riêng, tổng vẫn phình như baseline 1.8 GB). `MaxAge` đẩy entry nguội; `RecentUseGrace` (5 phút) bảo vệ in-flight restore; `MinFreeDisk` dừng ghi khi ổ đầy; `LogMaxBytes`/`LogMaxFiles` rotate telemetry/shadow; `PruneAsync` chạy sau `Put` với try-lock (D-053) để không block compile. Mtime thư mục chỉ phản ánh lần ghi thật — **không `Chtimes` trên hit**; dữ liệu rebuildable không `fsync`.

## 5. Debug/ID debt contract

`DebtFlags` trên `Generation` khai báo rõ tập luật đang hoãn (VD DEBT-001 derived ID từ declaration-site). Điều đó giúp archguard/test biết hành vi nào là nợ có kiểm soát, không phải lỗi ngầm; mọi nợ có entry trong `.agents/memory/DEBT.md` kèm test khóa hành vi hiện tại và trigger mở lại.
