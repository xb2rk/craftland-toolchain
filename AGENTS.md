# AGENTS.md — craftland-toolchain (v2.5 bring-up)

Luật làm việc cho mọi agent/worker trong repo. File này thắng mọi thói quen mặc định của model.

## Trạng thái nhánh

- Branch đang làm: `v2.5` — rewrite compiler từ đầu (compiler-v2.5), port hành vi V1 theo hạng mục, tối ưu kiến trúc ngay từ đầu.
- `archived/compiler-v1/` = V1 gốc (reference hành vi, đóng băng).
- `archived/compiler-v2/` = V2 gốc (reference cấu trúc/bài học, đóng băng).
- `archived/agents/`, `archived/docs/` = tài liệu/plan/audit cũ (giữ để tra cứu bằng chứng).
- `corpus/`, `lab/oracle/`, `lab/stock-oracle/` = tài sản corpus/oracle giữ nguyên.

## Đọc theo thứ tự (mỗi lần bắt đầu session)

1. `AGENTS.md` (file này).
2. `docs/REFERENCE-INDEX.json` và `.agents/REFERENCES.md` — đường dẫn/hash máy thật; **không mò/đoán path**.
3. Evidence liên quan trong `archived/agents/memory/` (`DECISIONS.md`, `DEBT.md`, `FACTS-REBOOT-AUDIT.md`) khi chạm khu vực có lịch sử.
4. Tài liệu spec authority: `project.fc-format/docs/GRAMMAR.md` (xem bảng References).

## References máy thật (read-only trừ cache.root)

| ID | Đường dẫn (token, expand bởi `crafttool doctor`) | Vai trò |
| --- | --- | --- |
| `studio.resources` | `${LOCALAPPDATA}\Programs\Craftland Studio\resources` | `app.asar` / `app.real.asar` (stock backup) |
| `compiler.release` | `${LOCALAPPDATA}\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release` | stock `fccompile.exe` OB56 1.14.1, 48 `.fcc`, `BuiltinSymbol.json`, `UGCMetaTypeMap.bytes` |
| `compiler.release.1140` | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release` | pin `fccompile.exe` 1.14.0 |
| `project.pvz` | `${PROJECTS_ROOT}\PlantsVsZombiesFCC` | project thật + `Temp\UGCLanguage\editorGen` + `Assets` |
| `project.fc-format` | `${PROJECTS_ROOT}\PlantsVsZombiesFCC\tools\fc-format` | `docs/GRAMMAR.md` (authority ngữ pháp/ngữ nghĩa số 1); `docs/GRAMMAR_AND_SYNTAX.md`, `docs/ARCHITECTURE.md` phụ |
| `ext.ffugclanguage` | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0` | `dist/server_syntax.js`, `library/release`, copilot instructions |
| `project.digapet` / `project.fish-it` / `project.lethalrun` / `project.plantsvspet` / `project.stealapet` | `${PROJECTS_ROOT}\<DigAPet\|fish-it\|LethalRun\|plantsvspet\|StealAPet-2611041441-build>` | 5 project test/parity còn lại (mỗi project: `Assets` + `Temp\UGCLanguage\editorGen`) |
| `cache.root` | `${LOCALAPPDATA}\craftland-toolchain\cache` | cache local (bounded policy) |

Token: `${LOCALAPPDATA}` = `os.UserCacheDir()`, `${APPDATA}` = `os.UserConfigDir()` (Roaming),
`${USERPROFILE}` = `os.UserHomeDir()`, `${PROJECTS_ROOT}` = `$CRAFTLAND_PROJECTS_ROOT` (đặt per-machine,
vd `D:\Craftland Projects`; chưa đặt thì `doctor` skip các ref project, không fail).
**Không bao giờ commit username/path tuyệt đối của một máy** — hash pin trong registry là phần máy-độc-lập.

Không khẳng định "không có môi trường" khi chưa kiểm tra path/hash.

## Mục tiêu v2.5

- Rewrite từ đầu trong `compiler-v2.5/` (module mới, song song, an toàn), **port hành vi V1 theo hạng mục**.
- Tối ưu kiến trúc ngay từ đầu: single-read snapshot, typed contract/IR/diag, boundary sạch.
- Sau khi hành vi V1 ổn trên v2.5 và corpus/core/edge/false-positive xanh, mới mang mảnh V2 vào dần.

## Cấu trúc đích

```text
compiler-v2.5/
  cmd/fccompile/
  internal/
    contract/ dialect/ source/ toolchain/
    frontend/{lexer,parser,ast}/
    sema/ ir/ lower/ emit/ assembly/ validate/
    session/ oracle/
  testdata/{core,edge,false_positive,corpus_v1,corpus_v2,corpus_v2_recomp}/
```

## Luật kỹ thuật (bắt buộc)

- **Single-read**: source/toolchain đọc 1 lần, truyền `Snapshot/Generation` immutable; phase sau không đọc đĩa.
- **Typed > stringly**: không `map[string][]any`, không diagnostics chuỗi/regex parse ngược, không TypeText suy nghĩa. Wire field dùng handle typed (không `set(schema,field string,...)`).
- **No hardcode vá lỗi**: cấm thêm `if/switch/case` khóa theo tên project/enum/graph/ID để hạ diagnostic. Mọi rule phải có nguồn (GRAMMAR/OB56/mirror/descriptor/stock pin) + fixture.
- **No dual-path/shim**: thay package thì xóa đường cũ trong cùng increment; không "tạm thời" không hạn.
- **Seam từ đầu**: cache/incremental/parallel/hot-reload không nằm trong core packages (`frontend/sema/ir/lower/emit/assembly/validate`). `session` orchestrate; core thuần.
- **OB56/GRAMMAR-first**: đọc GRAMMAR/authority trước khi code rule; stock/oracle dùng để pin/confirm, không phải debugger mò mù.

## Luật test / evidence

- **Được phép chạy test** (user đã cho phép cho v2.5 bring-up): unit/package/fixture, core/edge/false-positive, corpus v1/v2/v2-recomp, oracle/stock parity, và project-full thật khi cần xác nhận hành vi.
- Mọi xác nhận phải có **lệnh chạy thật + output**; không báo "xanh" bằng đọc code.
- Mỗi thay đổi hành vi: fixture/expected + nguồn trước/sát khi implement; không vá theo output mà không có invariant.
- Khi bế tắc binary/wire không giải thích được: dùng REA/IDA/Ghidra evidence (raw dump ngoài Git), không copy decompile vào production.

## Lệnh chuẩn

```bash
go test ./compiler-v2.5/... -count=1
go run ./tools/cmd/crafttool doctor
```

## Kỷ luật thực thi

- Increment nhỏ, revert được. Mỗi increment: test đỏ/expected -> implement -> xóa cũ -> chạy suite liên quan -> ghi evidence.
- Không tạo git branch mới khi chưa có lệnh tường minh.
- Trước khi báo xong: chạy suite liên quan, `go vet`, và kiểm tra dấu hiệu nợ (dual-path, stringly keys, đọc file lặp trong core, hardcode project-specific).
