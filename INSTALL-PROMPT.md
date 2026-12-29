# Cài đặt craftland-toolchain — hướng dẫn cho AI coding agent

Người dùng chỉ cần nhắn 1 câu với agent đang làm việc trong repo này:

> Đọc `INSTALL-PROMPT.md` và làm theo hướng dẫn cài đầy đủ cho tôi.

Agent đọc toàn bộ file này rồi thực hiện tuần tự. Mục tiêu là cài **đầy đủ**: toolchain dev (`bootstrap` + `verify`) và cài vào Craftland Studio (`scripts/install.ps1`).

## Luật làm việc

- Chạy từng bước, nêu lệnh trước khi chạy, báo kết quả/exit code sau mỗi lệnh. Fail ở bước nào thì dừng ở bước đó, báo nguyên văn output, không tự bịa cách sửa, không bỏ qua gate.
- Không có shell (chat thuần): mỗi lần chỉ đưa 1 khối lệnh PowerShell của bước hiện tại, chờ người dùng dán output về rồi mới đi tiếp.
- Nguồn sự thật về version là `README.md` + `package.json` + `go.work` trong repo sau khi clone; khác bảng dưới đây thì repo thắng, báo lại chỗ khác.
- Được phép: cài tool thiếu bằng `winget`, `git clone` / `git pull --ff-only`, `npm ci`, chạy `crafttool bootstrap|verify`, chạy `scripts/install.ps1`.
- Cấm: `git reset`/`clean`/`stash`, xóa thư mục, sửa `tools/stock-hashes.json`, copy đè để né lỗi hash, tải Craftland Studio từ nguồn lạ, commit/push code, xin hoặc in token trong chat.
- Cần quyền Admin (UAC): không tự nâng quyền hay né quyền; dừng lại, hướng dẫn người dùng mở PowerShell "Run as Administrator" rồi chạy lại đúng lệnh của bước đó. Các bước đều chạy lại an toàn.
- Cấm tự đóng Craftland Studio ở mọi bước: không dùng `taskkill` / `Stop-Process` / `CloseMainWindow` hay lệnh tương đương, kể cả khi file đang bị khóa. Đóng Studio luôn do người dùng chủ động làm sau khi tự lưu tiến trình — force-close lúc đang sửa UI chưa lưu là mất việc. Agent chỉ nhắc và hỏi xác nhận theo Bước 5; chưa được xác nhận thì dừng, không đi tiếp.

## Tham số

- `REPO_URL`: `https://github.com/xb2rk/craftland-toolchain.git`
- `TARGET_DIR`: mặc định `$HOME\Documents\Git\craftland-toolchain`; nếu thư mục hiện tại đã có `go.work` thì dùng chính thư mục đó, không clone lại.
- `STUDIO_DIR`: để trống cho script tự dò; chỉ đặt khi người dùng chỉ định (hoặc biến môi trường `CRAFTLAND_STUDIO_DIR`).

## Bước 1 — Kiểm tra toolchain

Chạy: `git --version; go version; node --version; npm --version` (terminal mới nếu vừa cài tool).

So sánh theo số, không so chuỗi: Git có mặt và tương đối mới; Go `>= 1.27.5` (repo pin `1.27.5` trong `go.work`, `compiler/go.mod`, `tools/go.mod` — mới hơn thì đạt nhưng ghi chú lệch pin); Node `>= 24` (CI dùng 24, cao hơn vẫn đạt, không hạ cấp); npm `12.x` (`package.json` pin `npm@12.0.2`).

Thiếu/sai thì cài/sửa bằng winget rồi đóng terminal, mở lại, kiểm tra lại:

```powershell
winget install --id Git.Git -e --accept-package-agreements --accept-source-agreements
winget install --id GoLang.Go -e --accept-package-agreements --accept-source-agreements
winget install --id OpenJS.NodeJS.LTS -e --accept-package-agreements --accept-source-agreements
```

Đã có nhưng cũ thì thay `install` bằng `upgrade`. npm sai khác `12.x` thì sửa riêng: `npm install -g npm@12.0.2`. Chưa mở lại được terminal thì refresh PATH:

```powershell
$env:Path = [System.Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [System.Environment]::GetEnvironmentVariable('Path','User')
```

Không có winget: dừng, đưa link chính thức (go.dev/dl, nodejs.org, git-scm.com) và chờ người dùng cài tay. Cả 4 tool chưa đạt thì không đi bước 2. Lưu ý: `crafttool doctor` ở bước sau chỉ kiểm tra có mặt tool, không so version — bước này là nơi so version.

## Bước 2 — Clone / cập nhật repo

- Workspace chưa có repo (vừa được gửi nội dung file này): clone `REPO_URL` vào `TARGET_DIR`, mở repo đó rồi tiếp tục từ bước này.
- `TARGET_DIR` trống: clone vào. Đã là repo đúng `REPO_URL`: chạy `git status`; sạch thì `git pull --ff-only`, bẩn (modified/staged/untracked lạ) thì dừng, liệt kê file bẩn và hỏi người dùng. Đã tồn tại nhưng không phải repo này: dừng, hỏi thư mục khác.
- Clone bị hỏi credentials hoặc 403: dừng và báo (repo có thể private/lỗi mạng); đừng bảo người dùng dán token vào chat.

```powershell
git clone <REPO_URL> <TARGET_DIR>
cd <TARGET_DIR>
```

Xác minh có đủ `go.work`, `package.json`, `package-lock.json`, `VERSION`, `tools/cmd/crafttool`; thiếu thì dừng và báo. Ghi lại `git branch --show-current` và `git rev-parse --short HEAD` cho báo cáo cuối.

## Bước 3 — Bootstrap

```powershell
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool bootstrap
```

`doctor` phải in `doctor: OK`. `bootstrap` kiểm tra `go`/`node`/`npm` rồi chạy `npm ci` khi thiếu prettier; đã có prettier thì nó bỏ qua — bình thường, không phải lỗi. Đừng tự chạy `npm ci` tay trước bước này.

## Bước 4 — Verify (gate trước khi đụng vào Studio)

```powershell
go run ./tools/cmd/crafttool verify
```

Tiêu chí đạt: exit `0` và in `[verify] OK` (gofmt/prettier có thể chỉ cảnh báo; `go vet`/`go test` fail là fail thật). Fail thì dừng: báo step fail + nguyên văn output, hỏi người dùng quyết định. Không tự thêm `--skip-format` để lách, và chưa được sang bước 5.

## Bước 5 — Tiền kiểm Studio

- Trước khi cài, agent phải tạo một option hỏi trong chat (dùng cơ chế lựa chọn của harness nếu có, kiểu Claude/Codex hỏi lựa chọn; chat thuần thì liệt kê thành text và chờ người dùng trả lời) với đúng câu hỏi: "Bạn đã lưu hết tiến trình để đóng Craftland Studio?" Kèm hai lựa chọn: (1) "Đã lưu hết tiến trình, tôi tự đóng Craftland Studio" — chỉ khi người dùng chọn mục này mới được sang Bước 6; (2) "Chưa lưu xong" — dừng ngay tại bước này, không chạy lệnh cài và không tự đóng Studio; chờ người dùng báo đã lưu/đã đóng xong thì hỏi lại. Nếu sau khi cài xong cần đóng/mở lại Studio để áp dụng bản patch, hỏi lại đúng câu này trước khi nhắc người dùng đóng/mở; agent không tự đóng hay tự mở Studio hộ.
- `StudioDir` tự dò theo thứ tự: `%LOCALAPPDATA%\Programs\Craftland Studio`, `%ProgramFiles%\Craftland Studio`, `%ProgramFiles(x86)%\Craftland Studio`. Không tìm thấy: dừng, hỏi người dùng đường dẫn. Không tự tải Studio.
- Studio trong `Program Files`: cài cần PowerShell Admin theo luật ở trên.
- Hash-guard: install chỉ chạy khi hash của `resources\app.asar` hoặc `resources\app.real.asar` khớp `tools/stock-hashes.json`. Lệch hash là dừng có chủ đích — không sửa file hash, không copy đè.

## Bước 6 — Cài đầy đủ vào Studio

```powershell
pwsh -ExecutionPolicy Bypass -File .\tools\install.ps1
```

Thêm `-StudioDir "<đường dẫn>"` nếu người dùng chỉ định. Script sẽ build `fccompiler`, backup stock 1 lần thành `*.real.exe` trong slot `resources\LocalData\Utilities\UGCLanguage\release` rồi thay binary; build `app.asar` từ stock đã verify hash (tự `npm ci` trong `asar/` nếu thiếu) rồi áp vào `resources\app.asar`.

Thành công khi thấy `Install completed successfully.` và Summary kiểu `compiler: installed; app.asar: built+applied`. Exit code: `0` thành công, `1` lỗi chung, `2` tham số/hash không khớp, `3` thiếu prerequisite, `4` không thấy đường dẫn — gặp mã nào báo đúng mã đó kèm bước con đã fail. `Permission denied` thì hướng dẫn chạy lại bằng pwsh Admin (chạy lại an toàn vì backup chỉ tạo 1 lần); còn `crafttool` exit `1` là lỗi môi trường/verify, `2` là lỗi dùng lệnh.

## Bước 7 — Kiểm tra sau cài & gỡ cài

```powershell
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool version
```

Xác nhận trong thư mục Studio: có các file `*.real.exe` trong slot (bằng chứng đã backup stock), có `resources\app.real.asar`, hash của `app.real.asar` khớp `tools/stock-hashes.json` còn `app.asar` hiện tại khác hash stock (đã được patch). Mời người dùng tự mở Craftland Studio chạy thử 1 project nhỏ (agent không tự mở Studio hộ); UI lỗi ngay sau cài thì gỡ bằng lệnh dưới đây để khôi phục stock rồi báo lại nguyên nhân quan sát được.

Lệnh gỡ cài khi cần (khôi phục `*.real.exe` và `app.real.asar`, có thể cần Admin):

```powershell
pwsh -ExecutionPolicy Bypass -File .\tools\uninstall.ps1
```

## Báo cáo cuối (bắt buộc, bảng ngắn)

- Version Git/Go/Node/npm đã dùng.
- `TARGET_DIR`, branch và commit (`git rev-parse --short HEAD`).
- Kết quả `doctor` / `bootstrap` / `verify`.
- `StudioDir` đã dò được, dòng Summary của `install.ps1`.
- Đã thấy backup `*.real.exe` + `app.real.asar` chưa; lỗi/thiếu sót còn tồn (ghi "không có" nếu sạch).
- Trạng thái xác nhận ở Bước 5: người dùng đã chọn "Đã lưu hết tiến trình" chưa (đã xác nhận / chưa xác nhận nên dừng cài đặt).
