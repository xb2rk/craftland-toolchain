# Editor flow map — app.asar / EditorApp / GameApp recon

Trạng thái: living doc, lát dọc đầu tiên (open → import → compile → Build/Run → GameApp → Publish).
Ngày chốt lát này: 2026-12-31.

## Bằng chứng nền và cách tái lập

- Nguồn duy nhất cho lát này là **stock đang cài** `app.real.asar`
  SHA-256 `217919f56b484538cdf0c72135431015d625240e373bbe89534bead9395e4e12`
  (`FE 1.20.4830487`, showversion `1.20.2`, env `prelive`, 631 files).
  Thư mục `Git\app.asar` cũ là bản extract đã patch của stock cũ hơn — chỉ dùng làm baseline đóng băng, không dùng làm nguồn recon.
- Tái lập (không sửa stock, output nằm ngoài repo):

```bash
node scripts/recon/stock-extract.mjs
node scripts/recon/beautify-all.mjs
```

- Beautify = Prettier format lại JS minified. Nó khôi phục cấu trúc đọc được nhưng **không** đổi tên biến, không có source map (stock không kèm `.js.map`), không phải source gốc.
- Wasm (`EditorApp.wasm` 49,837,999 bytes, `GameApp.wasm` 122,482,059 bytes) là Unity WebGL/IL2CPP. Lát này chỉ học **ranh giới** (loader, symbols, chuỗi trong `.data`, bridge JS↔wasm), không decompile thân hàm IL2CPP.
- Quy ước nhãn: `[code]` = đọc trực tiếp trong JS đã beautify; `[file]` = kiểm tra file thật trong project; `[symbols]` = `*.symbols.json`; `[strings]` = chuỗi trong binary; `[todo]` = chưa kiểm chứng runtime.

## 1. Bản đồ tiến trình / cửa sổ

Electron main process là `background.js`. Mọi `BrowserWindow` đều bị main ép
`webSecurity:false, sandbox:false, nodeIntegration:true, contextIsolation:false`
và forward process argv (trừ `--remote-debugging-port`/`--exts`) thành
`webPreferences.additionalArguments`, kèm `--window-id`, `--main-window-id`,
tuỳ chọn `--ipc-project-scope` và `--exts`. Renderer vì vậy gọi Node API trực tiếp (`fs`, `child_process`) — đây là bề mặt instrumentation chính. `[code]`

| Cửa sổ                     | Entry                                                                | Vai trò                                                                                                                                               | Wasm                                       |
| -------------------------- | -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| Launcher / project manager | `index.html` → `index.*`                                             | Mở project: lock file + `OpenWindow("editorview.html", --project-url=..., --project-open-type=open, --project-name/id/access-key, --aismith-enabled)` | —                                          |
| Editor                     | `editorview.html` → `common~ED` + `common~E` + `editorview.*`        | Project module (GFile tree), scene/UI editor, compile, Build service phía UI, Publish UI                                                              | **EditorApp** trong cửa sổ này             |
| Game client (×N)           | `gameview.html?clientid=10000+i&runnerClient=i&...`                  | Chạy game thật cho từng client                                                                                                                        | **GameApp**, một instance riêng mỗi cửa sổ |
| Debug/Logic                | `debugView.html` (mở từ Run khi không phải Offline và DebugMode bật) | Load lại project ở chế độ `readOnly=true` để sửa ECA/debug; nhận `--eca-folder`, `--project-url`, `--project_win_id`                                  | — (không instantiate Unity) `[code]`       |

`index` còn có đường preview nội bộ mở `editorview.html` với
`--project-open-type=preview --project-name=preview --project-id=preview`
(BUS preview master trong chunk `1370`). `[code]`

## 2. Mở project (editorview)

Chuỗi gọi chính trong chunk `common~ED` (project module):

```text
index._routeToEditor
  -> OpenWindow(editorview.html)
  -> project.LoadProject(path, info)
       UnloadProject(); ipc "ipc.app.openProject"
       Unity bridge: Message("InitProjectRoot", projectFolder) khi EditorApp sẵn sàng
       loadProject(path, progress)
       postLoadProject()          // ghi lại projectFiles + saveProjectInfo
       onEvtProjectLoaded.Fire()
```

`loadProject` làm theo đúng thứ tự:

1. `setProjectPath`: suy `assetFolder`, `settingFolder`, `Libraries/`,
   `Temp/` (+ `Temp/trash`), `packageFolder = StreamingAssets/webgl/`.
2. Xoá/tạo lại `Temp/trash`; `loadInfo()` đọc `<projectFolder>main.gproj`
   (log rò rỉ literal này khi `_newlyCreated`), đặt `ProjectNamespaceId`.
3. `loadCache()`: đọc `Temp/ProjectCache/filecahce.json` (đúng tên này)
   lấy `projectFiles: {fileId -> path}`. Đây là bản đồ duy nhất còn sống qua restart; cây GFile không được persist. `[file]`
4. Lấy project type; gọi `RequestCacheServerUrl(projectFolder, projectInfo.cachePort)`
   qua IPC `ipc.app.getCacheServerUrl` xuống main process (mục 3).
5. Tạo `Libraries/`; bắn `onEvtProjectLoadPackage(rootLibraries)`.
6. Đọc `<ExtraDataRoot>/Package/official_package.csv`. Với row
   `type=library, import=force`: **copy lại** `.library` + `.library.meta`
   từ package dir sang `Libraries/` **mọi lần mở**, bất kể đã mới hay chưa. `[code]`
7. `loadLibrary(...)` cho từng official library cần thiết/tuỳ chọn, rồi cho mọi file còn lại trong `Libraries/`.
8. `refreshResPackages()` → (trì hoãn) gửi `UpdateAssetBundle` sang EditorApp.
9. Ba pha import có dải tiến độ cố định:
   - `loadLastExistingFiles` 0–50% (trong đó `ve()` prepare 0–30% của tổng, vòng llf 30–50%),
   - `importFolder(Assets)` 50–75%,
   - `importFolder(ProjectSettings)` 75–99%.
10. `logLibraryFabIssues`, `addFileWatcher()`.

### 2.1 `loadLastExistingFiles` (warm path)

- Nếu `projectFiles` rỗng/null → trả progress 1 ngay. Đây là lý do cold-open (xoá `Temp`) **không bao giờ chạy `ve()`**. `[code]`
- Nếu không read-only: `preparedImports = await ve(projectFolder, projectFiles, id => !!FindGFile(id), progress)`.
- Vòng tuần tự trên mọi entry của `projectFiles`:
  `ExistsSync + StatSync + Meta.Create`(đọc `<path>.meta`) → thiếu `fileId` thì gán key của `projectFiles` rồi `Save` đồng bộ → khớp thì `await importSingle(path)`, lệch thì warn `"ignore preload since fileid changed"` và bỏ qua.
- `preparedImports.clear()` trong `finally`.

### 2.2 `ve()` — khâu chuẩn bị trước khi import

`ve` dùng pool `ye = 4` worker. Ứng viên chỉ gồm file mà descriptor có
`onPrepareImport`, chưa có GFile theo id, và stat là file. Mỗi ứng viên:

```text
meta = Meta.Create(fullPath)
if meta.fileId != projectFiles key -> skip
fp0 = fingerprint(fullPath)            // không meta
fp1 = fingerprint(fullPath, meta)      // có meta
result = await desc.onPrepareImport(assetPath, meta)
if fingerprint(fullPath) == fp0        // file không đổi trong lúc prepare
  store { fingerprint: result.success ? fingerprint(fullPath, meta-sau-prepare) : fp1, result }
```

Descriptor nào không đăng ký `onPrepareImport` thì `ve()` bỏ qua hoàn toàn —
đây là gốc của mọi "warm mà vẫn convert lại" (mục 5). `[code]`

### 2.3 `_importSingle` — hợp đồng constructor bất biến

`importSingle` bọc toàn bộ `_importSingleMutex` (một mutex toàn cục).
`_importSingle(path, opts)`:

1. `FindGFileByPath` đã có và (`readOnly` hoặc không `update`) → return ngay.
2. Stat + suy type từ đuôi file/directory.
3. `meta = Meta.Create(path)`. Nếu meta có `fileId` đã tồn tại trong cây ở path khác → warn `duplicate guid`, ép `fileId` về id của GFile theo path (hoặc id mới) rồi `Save`. Nếu meta chưa có `fileId` (trừ read-only) → gán `existing?.fileId ?? guid()` rồi **`Save` đồng bộ ngay**.
4. GFile cũ cùng id mà `IsDirty()` → return luôn.
5. Có `onImport`: lấy prepared result **chỉ khi**
   `prepared.fingerprint === fingerprint(path, meta-hiện-tại)`, truyền vào
   `onImport(assetPath, meta, existingGFile|null, readOnly, preparedResult)`.
6. Không có `onImport`: tái dùng GFile cũ (xóa `content` nếu dirty) hoặc tạo bare `new GFile(...)`.
7. Đăng ký: gỡ GFile cũ khỏi parent → `desc.onInit(gfile)` → `addGfileInternal` (đăng ký path/id/resourceId/type, tự đặt mainScene nếu là scene đầu tiên) → `parent.AddChild(gfile)`.

Hệ quả kiến trúc: mọi đường tắt muốn bỏ qua import đều phải đi qua đúng các bước 5–7, nếu không sẽ thiếu `content`, `treeViewData`, quan hệ parent/children hoặc đăng ký cache mà các exporter ở mục 7–8 giả định. Đây là nguyên nhân cấu trúc của các lần hỏng gameview trước đây, không phải lỗi của wasm. `[code]`

### 2.4 `importFolder`

Đệ quy tuần tự: import folder → `ReaddirSync` → từng file
`importSingle` rồi `AddChild + Fire(CREATE)`, từng thư mục con đệ quy tương tự.
Tiến độ: mẫu số là `GetTotalFileCount` (đếm file bằng Dirent), tử số chỉ tăng
**sau khi** từng `importSingle` xong; callback ở pha này truyền
`filename = folder hiện tại` (biến thư mục cha), không phải file đang xử lý. `[code]`

## 3. Cache server (localhost, trong main process)

Renderer gọi IPC `ipc.app.getCacheServerUrl(projectFolder, cachePort)` →
`cacheServerManager.GetOrCreateServer` (một server/project path).
`cachePort` từ `.gproj` chỉ được dùng lại khi `>= 1000` và port chưa bị server
khác chiếm; ngược lại listen port ngẫu nhiên. URL trả về store vào
`ProjectInfo.cachePort` và đánh dirty project info.

Handler HTTP:

- Prefix đường dẫn mặc định: `<project>/Cache/<url>`.
- `/ld/`, `/cache/`, `/temp/` (không phân biệt hoa thường): `<project>/<url>`.
- Trả `application/octet-stream` mặc định; map tay `.js/.html/.css/.svg/.json/.wasm (application/wasm)/.png/.jpg`.
- Mọi request đều `console.log("load cache ...")` ở main process. `[code]`

Đây là đường GameApp/EditorApp tải resource lúc Run (mục 9), và là nơi duy nhất
mọi URL `CacheServerUrl + ...` trong JS trỏ tới.

## 4. `.meta`, fingerprint, và file `.info`

### 4.1 Meta cạnh file

- Path: `<asset>.meta`, JSON do serializer nội bộ (`nb`) ghi với `space:2`.
- `Meta.Create(path)`: đọc+parse JSON nếu có; parse fail → meta rỗng (chỉ logged).
- `Save(path)`: ghi đồng bộ toàn bộ object.
- Replacer của serializer **loại mọi key bắt đầu bằng `__`** — vì vậy
  `meta.__infoMd5` chỉ sống trong RAM của phiên, không bao giờ persist. `[code][file]`
  (đã kiểm chứng: mọi `.gif.meta` thật chỉ có `fileId` + `AtlasUUID`;
  `.fab.meta` chỉ có `fileId`/`manifest`/`version`.)
- Handler tự thêm field lên meta object: FBX lưu cả `manifest`
  (Meshes/BoneInfos/Anims/ManifestJSON) vào `.meta`; audio/texture lưu
  `properties` + `version`; material không có handler import riêng.

### 4.2 Fingerprint `fe.v` (module 74310)

```text
md5( serializer(meta) + "," + size + "," + mtimeMs )
```

Không phải content hash: đổi mtime (copy/touch) là đổi fingerprint; meta lớn
(FBX chứa cả cây xương) bị stringify mỗi lần gọi. `ve()` gọi 3 lần/file ứng viên,
`_importSingle` gọi lại, `CheckCacheUpToDate` gọi thêm cho nguồn và từng output. `[code]`

### 4.3 Cache info `<dir>.info`

`SaveCacheInfo(dir, sourcePath, meta)` (module 59661) ghi `<dir>.info`:

```json
{ "infoMd5": fingerprint(source, meta), "path": "…", "files": [ { "path": "\\…", "infoMd5": fingerprint(file, null) } ] }
```

quét đệ quy sync toàn bộ `dir`. `CheckCacheUpToDate(path, meta)` đọc file đó:
khớp nguồn + khớp từng output → `true`; lệch → **xoá** `<dir>.info` và chính
`<project>/Cache/<fileId>` rồi trả `false` (trừ khi caller truyền cờ cấm xoá).
Đây là cache-verdict có side effect phá cache, không phải phép kiểm tra thuần tuý. `[code]`

## 5. Handler theo loại file — ai có prepare, ai convert lại mỗi lần mở

Đăng ký descriptor trong `common~ED` (hàm → module):

| Loại                     | `onPrepareImport`               | `onImport`       | Cache đích chính                                                           | Ghi chú đắt                                                       |
| ------------------------ | ------------------------------- | ---------------- | -------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| Texture png/tga/jpg/jpeg | có (`I.kS`)                     | có (`I.zl`)      | `Cache/<fileId>/{WebGL,webgl-noresize}/<fileId>.pvr` + `imageInfo.json`    | PVR spawn/trúng-cache theo `imageInfo.json` (mục 6)               |
| Sound wav/mp3/ogg        | có (`G.Zv`)                     | có (`G.fG`)      | `Cache/<fileId>/*` + `Cache/AudioMetadata/<fileId>.json`                   | `ImportAudio.exe`                                                 |
| FBX                      | có (`D.T9`)                     | có (`D.Xf`)      | `Cache/<fileId>/Common/<fileId>/`                                          | `ImportFBX.exe` + `Mesh2ColliderMesh.exe`, manifest vào `.meta`   |
| GIF                      | **không**                       | có (`R.q` → `z`) | `Cache/Gif/<fileId>/{source.gif,frames/*.png}` + `Cache/Atlas/<AtlasUUID>` | trích frame + đóng atlas lại mỗi lần (mục 5.4)                    |
| FAB (AssetBundle)        | **không**                       | có (`T`)         | `Cache/<fileId>/{Client,Server,Manifest.json,…}`                           | đọc+JSZip toàn bộ `.fab` mỗi lần mở khi không read-only (mục 5.5) |
| Library `.library`       | n/a (đường riêng `loadLibrary`) | —                | `Cache/<libName>/`                                                         | xoá + unzip lại mỗi lần mở khi không read-only (mục 5.6)          |

### 5.1 Texture

- Prepare: nếu `Cache/<fileId>/WebGL/<fileId>.pvr` chưa có thì log "Texture import start";
  gọi convert cho WebGL, rồi (nếu thành công) convert tiếp biến thể
  `webgl-noresize`. `reimport` = file WebGL chưa tồn tại **trước** prepare.
- Convert `_`/`V`: khoá theo output-dir (Map promise-chain theo path đã lower-case);
  đọc `imageInfo.json` `{infoMd5: fe.v(source,null), format, version, readable}` —
  khớp cả bốn trường thì không spawn. Lệch thì spawn PVRTexToolCLI ra file tmp,
  prepend header 44 bytes tự chế (magic `5e 17 81 e6`, `uint32 readable` ở offset 4),
  rename đè, ghi lại `imageInfo.json`, cập nhật `.info`.
  Format theo alpha/mipmap/maxsize: Android `ETC2_RGBA/RGB`, iOS `ASTC_6x6`,
  WebGL `BC3/BC1`, kèm `-flip y`, tuỳ `-m`, `-r w,h`.
  Binary ETC2 (không phải TGA) dùng `PVRTexToolCLI_etc2.exe`, còn lại `PVRTexToolCLI.exe`.
- Import: convert WebGL (cache-hit khi prepare đã chạy), riêng `.tga` dựng thêm
  `preview.png`; đặt `meta.__infoMd5 = fe.v(source)` trong RAM; `info` = kích thước/pixel
  đọc tại chỗ; fire-and-forget việc dựng biến thể `webgl-noresize` + thông báo
  `UpdateResourceByData` (URL qua CacheServer) cho EditorApp đọc texture.
- Điểm nóng: `fe.v` + đọc/ghi `imageInfo.json` + stat lặp lại ở `ve` → `_importSingle` → handler, dù không spawn. `[code]`

### 5.2 FBX

- Prepare (`Q`): đạt khi `meta.properties.Common` tồn tại, `meta.version == "1.6.5"`
  và `checkFBXCacheUpToDate` (đối chiếu `Common/<fileId>.info` hoặc bản cũ
  `Cache/<fileId>.info`, gồm fingerprint nguồn-có-meta và từng file output;
  lệch thì **xoá** `Cache/<fileId>`). Miss → xoá root cache, chạy convert, rồi
  `SaveCacheInfo(CommonDir)` + `meta.Save(source)` (manifest được ghi vào `.meta`).
- Convert (`W`): `ImportFBX.exe <src> <destDir> "globalscale=<n>;meshlimitation=<n>[;enabletangent]"`
  → với mỗi `.~@FFFUB`/`.~@FFSKIN` lại spawn `Mesh2ColliderMesh.exe <mesh> <mesh~@FFMC>`
  **tuần tự trong cùng handler** → đọc lại thư mục output: `.sk` decode protobuf
  `UGCResSkeletonData`, `.Anim` parse header cũ (magic `100,98,158,134`) hoặc decode
  `UGCResAnimClipData` rồi xoá `NodeAnim/FloatAnim`, `.json` là manifest của importer
  (`ImportSucceeded`, `MeshDetail` kèm transform/material index).
- Import (`U` + `Y`): dùng `meta.manifest` đã persist để dựng cây GFile con
  (mesh `.mesh`, anim `.anim`, skeleton) với `info` gồm `OrgExtName`, `MeshName`,
  `Transform`, `SubMeshCount`…; gửi từng mesh/clip sang EditorApp bằng
  `UpdateResourceByData` (data = URL CacheServer bọc marker). LOD/collider-LOD
  (`ne`/`ie`/`ProcessLODGeneration`/`TryBuildMeshPack`) chạy bất đồng bộ:
  có lúc đọc `.info` mặt đã lưu, có lúc `Request("RequestGetMeshInfo" | "RequestConvertLODV2" | "RequestBuildMeshPack")` sang EditorApp wasm. `[code]`
- Hệ quả fingerprint: vì `manifest` nằm trong meta, `fe.v(path, meta)` stringify
  cả cây xương/mesh mỗi lần tính. FBX là loại meta nặng nhất trong project thật. `[file]`

### 5.3 Audio

- Prepare: đủ `properties` + `version == "1.0.0"` + cả hai output
  `<name>.~@FFAUB` / `<name>-webgl.~@FFAUB` tồn tại + `CheckCacheUpToDate` → không convert.
  Miss → xoá `Cache/<fileId>`, spawn `ImportAudioTool/ImportAudio.exe <src> <destDir>`,
  bắt buộc có cả hai output, đặt `properties/version`, `SaveCacheInfo`.
- Import: kiểm tra lại hai output; gửi `UpdateResourceByData` (Audio, URL webgl)
  cho EditorApp; metadata (duration/sampleRate/channels) đọc bằng parser header WAV
  tự viết, fallback `AudioContext.decodeAudioData`, cache ở
  `Cache/AudioMetadata/<fileId>.json` key theo `fe.v(path)`. `[code]`

### 5.4 GIF — vì sao warm vẫn đắt

Handler `z` **không có prepare**, và kể cả nhánh read-only rẻ nhất vẫn:

1. `ReadFileSync` toàn file + parse bằng gifuct-js (`O5` lấy width/height, `Ud` lấy frames/delays).
2. Read-only: cần `Cache/Gif/<fileId>/source.gif`; dựng GFile từ cache nhưng
   `spriteNames/SpriteID` chỉ lấy từ `info` của GFile cũ — không có GFile cũ thì mất.
   Đặt `__infoMd5` trong RAM, **không** `Save`.
3. Không read-only: copy `source.gif`, trích **từng frame ra PNG tuần tự**
   (`pngjs` sync write), gọi `F(...)` để pack các frame vào một atlas mới
   (merge `merged_image.png` + `atlas.json` với `md5Info` từng frame), rồi
   fire-and-forget `Y(...)` đảm bảo `WebGL/merged_image.pvr` (spawn PVR nếu thiếu)
   và gửi Texture/Material/UIAtlas cho EditorApp.
   Đặt `AtlasUUID`, `info.spriteNames` từ `atlas.spriteInfos[].autoname`,
   `__infoMd5`, rồi `t.Save(...)` — nhưng serializer loại key `__*` nên
   `.meta` chỉ giữ lại `fileId` + `AtlasUUID` (đã kiểm chứng trên file thật). `[code][file]`

Tức là lần mở sau không có tín hiệu nào đã persist để bỏ qua việc trích frame;
atlas đối chiếu `sprite.md5Info` với `meta.__infoMd5` trong RAM nên thứ tự
atlas-load so với GIF-import quyết định atlas có bị dirty dây chuyền hay không. `[todo]`

### 5.5 FAB (AssetBundle) — vì sao warm vẫn đọc zip

Handler `T` (module 52924):

1. Không read-only: `A()` đọc **toàn bộ file `.fab`** (`ReadFileSync`) rồi JSZip mở
   `Manifest.json` — chỉ để kiểm tra UUID trùng và suy đường dẫn cache.
   Việc này chạy **trước** cache check.
2. `w()`: lệch version `1.0.0` hoặc `!CheckCacheUpToDate` → xoá `Cache/<fileId>`,
   `UnzipAsync` toàn bộ, parse lại Manifest, đổi tên `<Name>.pck → Client`,
   `<Name>_server.pck → Server`, `SaveCacheInfo` (ghi `.info` + `meta.Save`).
   Khớp → trả `2`, manifest lấy từ meta đã persist.
3. Dựng cây GFile con từ manifest (`k()`), prefab con đọc thẳng file
   `Cache/<fileId>/Files/<UUID>.prefab`; gửi EditorApp:
   `UpdateAssetBundle("<CacheServerUrl><fileId>/Client")`.

`CheckCacheUpToDate` ở đây đối chiếu cả fingerprint nguồn-có-meta lẫn từng file
trong cache — nhưng phí đọc zip của bước 1 đã trả trước khi có cơ hội dùng nó. `[code]`

### 5.6 Library (`.library`)

Đường riêng `loadLibrary(file)` trong project module:

1. Đọc toàn bộ `.library` vào RAM + JSZip `manifest.json` (không read-only vẫn vậy);
   `manifest.UUID` phải bằng tên file bỏ đuôi.
2. Không read-only: **xoá** `Cache/<libName>` rồi `UnzipAsync` lại toàn bộ — mỗi lần mở,
   cho cả library official (vốn vừa bị force-copy lại ở mục 2.6) lẫn library local.
3. `addLibraryGFiles`: dựng GFile tổng `LIBRARY` + cây con từ manifest
   (id dạng `<libUUID>://<childUUID>`, meta `resId/nsId`, preview lấy trong
   `Cache/<libUUID>/previews/Assets/...`), gắn UI module items.
4. `ResPackages` (nếu có EditorApp) → `loadResPackage`: file Desktop (`Client`/`WebGL`/`WebGL.pck`)
   được gửi `UpdateAssetBundle(CacheServerUrl + <libUUID>/<URL>)`; URL `WebGL/…` http thì
   gom thành map `RemappingABUrl`. `[code]`

### 5.7 Đường read-only (debugView)

`debugView` dùng cùng code load nhưng `readOnly = true` và một cây GFile riêng
trong cửa sổ debug:

- `ve()` bị bỏ qua hoàn toàn trong `loadLastExistingFiles`.
- Handler FBX/FAB/audio ở chế độ read-only **không convert**: FBX/FAB cần
  `manifest` đã có trong `.meta`; audio cần output cache đã có; GIF dùng nhánh cache.
  Thiếu là `null` + log, không spawn converter.
- Texture là ngoại lệ đáng ngờ: đường import của nó vẫn gọi convert WebGL
  (chỉ dựa vào `imageInfo.json`), cần probe runtime xác nhận trên project thiếu cache. `[todo]`

## 6. Tiến trình con ngoài (convert thật)

Mọi convert đều qua wrapper module 90141: `execFile(exe, args, {cwd?, windowsHide:true, maxBuffer:8MB})`
→ Promise `{succeeded, stdout, stderr}`. Không timeout, không trả handle để kill. `[code]`

| Tool (trong `LocalData/Utilities`)             | Cách gọi từ JS                                                        | Batch?                                                                                                                                                                              |
| ---------------------------------------------- | --------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ImportFBX.exe`                                | `[srcFbx, destDir, "globalscale=…;meshlimitation=…[;enabletangent]"]` | Không thấy chế độ batch trong call site; strings chỉ ra importer FBX SDK một file→một thư mục output. Coi là **1 file/lần spawn** cho tới khi có probe ngược lại. `[strings][todo]` |
| `Mesh2ColliderMesh.exe`                        | `[meshFile, colliderOutFile]` — chạy **mỗi mesh** sau ImportFBX       | Một file/lần                                                                                                                                                                        |
| `PVRTexToolCLI.exe` / `PVRTexToolCLI_etc2.exe` | `["-i", src, "-o", tmpPvr, ...formatArgs]`                            | `-i` nhận nhiều file chỉ cho cubemap/texture-array — không phải batch độc lập. Một texture/lần (nhưng texture module dedupe theo output-dir)                                        |
| `ImportAudioTool/ImportAudio.exe`              | `[src, destDir]` (`argc != 3` trong strings)                          | Một file/lần                                                                                                                                                                        |
| `fccompile.exe` / `fccompile_external.exe`     | spawn dài hạn, log theo boundary sentinel (mục 7)                     | —                                                                                                                                                                                   |

## 7. Compile FCG/FCC + EditorGen

Trong `editorview` (UGCLanguage module):

- Đường đi: `Temp/UGCLanguage/{compiled,editorGen,packages}`,
  `compiled/ScriptManifest.json`, `dirtyWords` nằm trong `compiled/`.
- `Compile()` thường: nếu đang trong Build scope (`buildScopeCount > 0`) trả ngay
  kết quả lần trước; nếu đang compile dở trả sentinel `Ha.o6`.
  `CompileForBuild()` thì chờ `compilingPromise` hiện tại rồi chạy compile mới.
- `CompileInternal(e=optimize, t=buildLabel)`:
  1. `refreshFcProjFile()` ghi `<project>/fcconfig.json` (includes=`Assets` + package dirs đủ mới).
  2. Đọc `dirtyWords` vào RAM (trừ khi `t`), rồi **xoá cả hai thư mục** `compiled/` và `editorGen/`, tạo lại, ghi trả dirtyWords.
  3. Không có file UGCLanguage nào → success ngay (không spawn, không regen).
  4. `GenerateEditorLib()` — sinh từ state trong RAM của editor
     (symbol setting, resource registration, entity đã load, ECAD):
     `EditorGenLib.fcc` ở root cho từng package (trừ `ff`), và
     `EditorGenSymbol.json`.
  5. Spawn compiler:
     `fccompile[.exe|_external.exe] -i <Assets;packages…> -o <compiled> -e <editorGen> -s <EditorGenSymbol.json> -g -bnd <boundary> [-d] [-c] [-beta]`
     - `-d` có mặt trừ khi optimize và config `skipoptimize` tắt.
     - `-c` có mặt khi `t` (đường Build release/prebuild qua `CompileForBuild(e, release||prebuild)`);
       luồng preview/editor thường không có `-c`. (Đây là nhãn kind mà patch toolchain đọc.)
     - Path compiler: ưu tiên `fccompile_external.exe` nếu tồn tại trong `Utilities/UGCLanguage/release`, ngược lại `fccompile.exe` cùng thư mục.
  6. stdout/stderr tách theo boundary string; từng dòng log vào editor log,
     regex `file:line` cho phép click mở file. Thoát 0 → `RefreshManifest` + hậu xử lý + `CheckModuleDepend`.
- `exportFCG` là span bọc `CompileForBuild` + thu hoạch output: đọc thư mục `compiled/`,
  file không đuôi → `UGCVersionControlData.ContentData` decode `UGCGraphDataV2` → `GraphData`;
  file `.fccb` → `UGCPreCompileAssembly` → merge vào level data. `[code]`

Ý nghĩa tối ưu: chi phí compile không chỉ là tiến trình `fccompile`;
`GenerateEditorLib` + xoá/ghi lại thư mục + đọc lại toàn bộ output là phần không tránh được trong chính JS editor.

### 7.1 Generator internals (recon 2027-01-01, plan B)

Pin đã kiểm chứng lại ngày recon: `app.real.asar` đang cài khớp
SHA-256 `217919f5…4e12` đã ghi ở đầu file; bản extract/beautify
dùng ở đây sinh từ đúng file đó (manifest
`editor-recon/stock/_recon-manifest.json`). `[file]`

Generator là class `jG` trong chunk `editorview` (khai báo
~121001), được `UGCLanguageModule` tạo một lần
(`editorLibGenerator = new jG(projectModule, this)`) và dùng lại
mọi compile. `[code]` Các đầu ra:

- `GenerateHeaderFile()` → `EditorGenLib.fcc` (root): nối chuỗi
  lần lượt import, custom alias, alias, tuple, component, enum,
  event, graph, rồi các enum chuyên biệt (economy/tag/round/
  AC/physical/visibility/data-table) do các method
  `Generate*` điền. `[code]`
- Với mỗi root package (trừ package có tên file `ff`):
  `GenerateHeaderFile(fileId)` → `<fileId>.fcc`
  (BA9iBjOL/sQGQ0ldo/wehss29x ở cả 7 project khảo sát). `[code][file]`
- `GenerateSymbolFile()` → `EditorGenSymbol.json`: một
  `FileSpaces` cho EditorGenLib + một entry mỗi root package,
  mỗi entry gồm Components/Events/Graphs/Enums/Tuples lấy từ
  cùng các `Generate*Symbol` nối tiếp (các symbol này cũng nạp
  `TypeIdToEditorIdMap` dùng chung với fcLogicHelper). `[code]`

**Đầu vào — toàn bộ là file trên đĩa, không cần state wasm:**
`[file]` đối chiếu với 7 project thật (PVZ/DigAPet/fish-it/
LethalRun/plantsvspet/StealAPet-build/Steal-An-Egg):

1. `ProjectSettings/ECATypeSetting.asset` (custom components:
   `TypeDefines` với `typeID`, `PropDefines`, `bases`, `label`),
   `ECAEnumSetting.asset`, `ECAEventSetting.asset`,
   `ECATupleSetting.asset`, `ECAAliasSetting.asset` — nguồn của
   `CustomTypeManager.GetTypeSettings/GetEnumSettings/
   GetEventSettings`. `[code][file]`
2. `ProjectSettings/EditorGenSymbolSetting.asset` — nhãn ghi đè
   do user đặt (`GenSymbol.{Components,Events,...}`); rỗng ở
   PVZ, thưa ở các project khác (0–69 mục). Tên trong
   EditorGenLib đi qua `GetScriptName`: nhãn ghi đè →
   `SanitizeString(label)` → `ScriptName` của ECA → tên nội bộ.
   Tên nội bộ của custom type là dạng tổng hợp sẵn trong
   setting (vd `CustomComponent37655923`), không phải thứ
   generator bịa lúc sinh. `[code][file]`
3. Builtin ECA description của stock: `ECA/description.ecad` +
   `ECA/UGCPropertyConfig.csv` ở public root, nạp vào
   `CurrentDescriptionFile` lúc khởi tạo editor
   (`initDescription`, chunk `common~ED`) — cung cấp
   `GetVarType/GetItem` (IntValue, ScriptName, label) cho type
   builtin lẫn custom đã đăng ký. `[code]`
4. Logic/ECAD graphs: các GFile loại `Y.QL/Y.aV` qua
   `FilterByGFileType` + dữ liệu biên dịch `Is.B()` — nguồn của
   các mục `declare graph` (vd `__BA9iBjOLzooSpawn…__` trong
   file package), **không** phải các file `Assets/*.fcg` (FC
   graph compile trực tiếp bằng fccompile). `[code]`
5. Resource registration: config loại resource dựng sẵn của
   stock (`a.wc.getAllConfigs()`) + dữ liệu con đã đăng ký từ
   `ProjectSettings/ResourceRegisteration.asset` (mỗi
   `refer`/`scriptName`), qua helper `PP.N8` (`common~E`) sinh
   declare graph `Res` + enum `ERes*`/`EResKey*`. `[code][file]`

**Cấp ID:** mọi symbol ID trong JSON là `IntValue` của ECA
(description file), tức các ID editor đã cấp và lưu bền trong
`typeID` của setting/description — generator chỉ *đọc*, không
cấp. `NameSpace.Name` là NamespaceId của project (token base64
6 byte lưu trong project; ba project dùng chung một template
(DigAPet/StealAPet-build/Steal-An-Egg) có chung token).
`UIDSeed = GetMaxTypeIdAsSeed() + 1` = max ID ECA đã dùng + 1
(sàn 100000; quan sát 100017–100741 trên 7 project). `[code][file]`

**Phần volatile — rào cứng:** ID của graph `Res` là
`"EDITOR_GEN_RESOURCE_REGISTERATION_ID" + Math.random()
.toString(36).substr(2, 9)`, tính **một lần lúc module JS load**
(`common~E` ~22193). Cả 7 project đều có hậu tố đúng 9 ký tự.
Hệ quả: output của `GenerateHeaderFile`/`GenerateSymbolFile`
thay đổi theo từng lần khởi động editor ở đúng điểm này —
không tồn tại bản sao byte-exact của một phiên editor khác.
Compiler của ta đã chuẩn hoá hậu tố này trong semantic digest
nhưng vẫn phải bust L3 theo phiên (suffix nằm trong bundle và
runtime resolve theo ID của phiên hiện tại; xem ghi chú
"Editor-session bust" trong `session/cache.go`). `[code][file]`

**Khi nào sinh:** `CompileInternal` xoá `compiled/` và
`editorGen/` rồi sinh lại từ đầu mỗi compile (mục 7 ở trên)
— editorGen là artifact phiên làm việc, không phải file
nguồn; bản trên đĩa của 7 project chỉ là tàn dư lần compile
cuối. Khi project load, module cũng tự compile nền một lần.
`[code]`

**Chưa xác định:** cơ chế biên dịch ECAD logic graph thành
vars/funcs cho `declare graph` (`Is.B()`); thứ tự merge
description builtin với custom setting khi trùng tên; cách
sinh graph ID dạng `<NamespaceId>.<token>` cho ECAD graphs;
nguồn gốc NamespaceId. `[todo]`

**Phán quyết cho phương án C (clone generator):** khả thi về
nguyên tắc cho mục đích headless — toàn bộ đầu vào đều là
file trên đĩa, generator là JS dựng chuỗi thuần, không có
wasm/state ẩn. Quy mô thật gồm port class `jG` (~1600 dòng
beautified) + resource helper + loader cho
`description.ecad` và trích xuất ECAD graph data. Clone sẽ
tương đương ngữ nghĩa, không thể byte-exact ở ID của `Res`.
Chỉ đáng làm khi có nhu cầu build không cần mở Studio.

**Trạng thái ghi nhận (2027-01-01):** phần "sinh lại mỗi
compile / tự compile khi mở project" ở trên là nhãn `[code]`
(suy từ `CompileInternal` xoá + sinh lại và listener
`OnEvtProjectLoaded`), chưa quan sát runtime mở lại editor.
**Spike lát 0 (2027-01-01, scratch prototype):** dựng lại mục
enum tùy biến của DigAPet chỉ từ `ECAEnumSetting.asset`
(sanitize theo `SanitizeString`, format giá trị theo
`GetFcEnumValueFromCustomEnum`, không cần `description.ecad`
vì mọi ID đều đã lưu trong setting): **75/75 khối enum khớp
từng byte** với `EditorGenLib.fcc` thật, và `typeID` trong
setting khớp `EditorGenSymbol.json` ở 75/75. Phần còn lại
của lib (127 enum) toàn bộ là đường resource `ERes*` — tức
phần khó còn là generator resource + ECAD declare graphs,
không phải cơ chế enum tùy biến. Cổng spike: **GO cho lát
1** (generator tối thiểu từ settings + description), với
điều kiện giữ nguyên thứ tự đo: field-diff từng section
trên cả 7 project trước khi tích hợp.

**Trạng thái lát 1–3 (2027-01-01, đã commit):** generator
trong `compiler/internal/editorgen` (+ CLI `cmd/editorgen`)
sinh đủ root `EditorGenLib.fcc` + `EditorGenSymbol.json`:
lát 1 enums/components/events/tuples/aliases, lát 2 ECAD
declare graphs đọc thẳng `.eca` (biến chứng harvest từ
`compiled/` là ngõ cụt — output compile không chứa blob
ECAD), lát 3 resource `Res`/`ERes*` từ
`ResourceRegisteration.asset` (resolve file theo `fileId`
như registry của editor, gồm mesh con trong `.fbx` và
`fab://`; lib sound qua `WorkshopAudio.csv`, lib texture
qua meta thư viện stock theo hash). Field-diff 7/7 project
khớp từng byte ở mọi section đã làm, kể cả text
`ERes*`/`Res` trong lib. Không byte-exact theo thiết kế
stock: enum ID + ID graph `Res` là `Math.random` mỗi phiên;
sprite atlas segment và widget ID đi theo cache/phiên
editor (harness chuẩn hoá riêng, SpN vẫn so cứng). Còn
deferred: enum đặc biệt (economy/tags/workflow/physics/
visibility/datatable) và file theo package.

**Trạng thái lát 4 (2027-01-01, đã commit):** enum đặc
biệt đầy đủ (economy money/shop, tag, phase từ cây
workflow + loc en FE/FF, physical/visibility layer,
datatable, ACState) ở cả root lẫn file package; file
theo package từ `Libraries/*.library` (zip: manifest +
`.eca`, thứ tự official_package.csv, trừ `ff`), mỗi
package một FileSpace trong symbol. ID đặc biệt probe
theo điều kiện nội dung (tag/layer/sheet rỗng thì không
tiêu thụ slot) sau tuples; `ECustomShop` cố định
`IDFloor` và được đánh dấu đã dùng trước khâu fix ID
settings (propID 100000 ở plantsvspet bị reset về 100009
— khớp snapshot). Field-diff 7/7 khớp cả lib package
lẫn symbol package. Còn deferred: section từ
`Cache/<pkg>/description.ecad` (stock GenerateFromECAD,
không có trong zip mẫu) và quyết định nối đường tự
sinh vào toolchain `LoadInputs`.

**Nối `LoadInputs` + vendor pin (2027-01-01, đã commit):**
`description.ecad` + Config subsets (WorkshopAudio.csv,
loc en FE/FF) được vendor byte-exact vào
`compiler/internal/editorgen/assets/` (sha256 pin +
`-text`, refresh cùng commit khi stock update như
GRAMMAR) và embed bằng `go:embed` — explicit path thắng,
embedded là fallback, nên sinh headless không cần extract
asar. `backend.LoadInputs` (chủ sở hữu nạp duy nhất) sinh
tier trong bộ nhớ khi thiếu snapshot trên đĩa nếu project
có `ProjectSettings` thật; gắn `EditorSHA` thì từ chối
sinh; `-no-generate-editor` để tắt. Chứng minh thật:
fccompile DigAPet với `-editor` trỏ thư mục trống →
exit 0, đủ 257 file, thư mục giữ nguyên trống (sinh trong
RAM); payload khác byte ở các file mang ID `Res`/`ERes*`
(random mỗi phiên như stock).

**Lát 5 (2027-01-01, đã commit):** `GenerateFromECAD`
được implement theo code stock đã giải mã: file
`Cache/<pkg>/description.ecad` (zip `.library` gốc →
editor unzip vào `Cache/<pkg>/` lúc `loadLibrary` →
`LoadAdditional` merge vào description model) sinh
events (cả hai platform, bug `void 0` của stock), varTypes
lọc `ModuleLib == pkg` (enum/tuple/component) và lonely
partials — kể cả hành vi stock chỉ append buffer khi có
ít nhất một lonely partial. DSL parser học thêm keyword
`partial`, `Label`, `out`, thứ tự events. Pin synthetic
qua fixture `Cache/testpkg/description.ecad`; chưa
byte-verify với stock vì chưa có zip mẫu thật (cách tạo
mẫu thật: đóng `description.ecad` vào gốc zip `.library`,
mở project trong Studio một lần). Row
`editorgen-headless` vẫn in-progress chờ mẫu thật đó.

Engram topic `editor-flow/recon` **đang blocked**: `mem_save`
bị server từ chối `identity-mismatch` ở cả hai lần thử
(commit `a285ecd` và lần retry sau đó), trong khi
`mem_doctor` báo store khoẻ 10/10 — lỗi nằm ở đăng ký
session phía server, không phải dữ liệu. Cho tới khi server
sửa xong, nguồn ghi nhận của recon này là chính mục 7.1 này
+ commit `a285ecd`; thử lại `mem_save` topic
`editor-flow/recon` khi ghi được sẽ bổ sung observation theo
đúng cặp quy ước của file.

## 8. Build service — exportFCG → resourceExport → finalExport → .pck/zip

Build service (`reserved.mod.build`, concrete class `wt`) dùng chung cho Run preview,
Prebuild, Publish. `Build(params)`:

1. `SaveProject(programic)` trước; fail thì dừng.
2. `OnBuild` bọc transaction `build`, `EnterBuildScope/LeaveBuildScope`
   (trong lúc này `Compile()` nền bị chặn).
3. Gửi EditorApp `Message("ClearCombineMeshResources", "1")` ngay đầu build.
4. Suy `K` từ `params.type` (mặc định `FERuntime`): `prebuild`/`release` giữ nguyên,
   còn lại về `FERuntime` (Internal/PGC-internal có nhánh riêng).
5. Dựng các exporter rồi `Prepare` theo chuỗi: ECA exporter → UI → scene →
   localization → resource → workflow/mod → FCG exporter.

Các span chính, đúng thứ tự:

| Span              | Việc thật                                                                                                                                                                                                                                                                                                                |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `exportFCG`       | `CompileForBuild` (mục 7) rồi collect `GraphData`/assembly vào `UGCLevelData`, export resource registration đã dùng, export ECA files bắt buộc. Bị `isCanceled` chặn trước/sau.                                                                                                                                          |
| `exportMainScene` | Scene exporter: duyệt hierarchy, qua EditorApp tải entity/content, thu thập resource vào collector, sinh dữ liệu terrain/vegetation/navmesh/collider. UI prefab được export trong lúc này nếu UI bật.                                                                                                                    |
| `modExport`       | Workflow/mod export (hoặc fallback: chỉ `AddStaticScript` cho ECA/ECA_CLIENT đã lọc).                                                                                                                                                                                                                                    |
| `exportUI`        | Export nốt UI đã load (không tự nạp thêm ở đây).                                                                                                                                                                                                                                                                         |
| `locExport`       | `LocData`: key list + ngôn ngữ mặc định.                                                                                                                                                                                                                                                                                 |
| (đồng bộ)         | `StripRedundantData`, đếm graph usage, kiểm tra chi phí/mặt mesh khi release.                                                                                                                                                                                                                                            |
| `resourceExport`  | Resource exporter `de.Export(historyCsv, K, progress, tx, isPublish)` — mục 8.1.                                                                                                                                                                                                                                         |
| `mergeGamedata`   | Merge `Cache/<libUUID>/FEUserLevelData.bytes` của từng RootPackageGFile (nếu có): `DownloadDesc` (phiên bản cao hơn thắng) + các trường level data (GraphData, LogicEntityDatas, PrefabData, Hud, CustomTypeMap, AllSceneData, LocData, BTreeData, ResourceData). Chỉ khi `isCanceled` ở ranh giới mới dừng.             |
| `finalizeLocData` | AI-translate loc data (nếu bật), progress 0.90–0.95.                                                                                                                                                                                                                                                                     |
| `finalExport`     | `ExportChunkData`, tách client/server (`vt.split`: bỏ graph không có cờ client — `declare == 0`, hoặc có restriction + server mà không client — khỏi bản client và strip ref tương ứng trong LogicEntityDatas/chunks), encode **cả hai** bản full+client thành `UGCVersionControlData`, rồi đóng gói theo `K` — mục 8.2. |

### 8.1 Bên trong `resourceExport`

`Ne.Export(...).` dùng `ResourceCollector.NewlyResources` mà các exporter trước đã tích luỹ:

```text
visit(stdlibrary.fab) -> meshCombine -> mergeModel -> packScene
  -> visit(lần 2) -> atlas -> [publish: check custom resources]
  -> strategy(packPckStrategies) -> buildPreview
```

- `visitResources`: duyệt từng resource mới. `.fab` → đóng gói AssetBundle từ cache + `stdlibrary.fab` mặc định.
  File thuộc library → thêm raw resource/ref-package tương ứng. File thuộc AssetBundle → thêm root bundle
  (animation clip tự đóng pcklet). Còn lại (default/sprite/readable-texture) → `pacPcklet` theo bảng loại→pckcfg.
  Entity có collider/bone-children → đóng collider/bone mesh ngay trong visit. Cuối lượt gọi `FinishLastCollect()` — lượt visit 2 chủ yếu để đóng gói phần meshCombine/scene exporter vừa phát hiện.
- `pacItem` đọc **cache đã convert**, không đọc source: texture lại qua PVR-ensure (spawn nếu `imageInfo.json` lệch),
  mesh đọc `Common/... .~@FFFUB/.~@FFSKIN` (LOD>0/colliderLOD>0 thì `TryBuildMeshPack` sang EditorApp trước),
  server mesh đọc `.~@FFMC`; material encode từ content đã load và viết lại texture-UUID thành nsResourceId;
  audio lại qua ensure-audio (spawn `ImportAudio.exe` nếu lệch); prefab/scene/ui load content rồi export qua exporter tương ứng và thu `CollectRelyOns`.
- `buildMeshCombinedResources`: `Request("GetCombinedMeshFiles")` sang EditorApp;
  keys `st-mesh-*`/`st-mat-*` đọc từ `Cache/statics/`, mesh tĩnh được convert sang collider
  (`-mc`) rồi đóng cả mesh + collider identity-transform.
- `buildAtlas`: `AtlasModule.BuildAtlases()` rồi từng atlas: thiếu `merged_image.png` → lỗi;
  `textureFileInfo != fe.v(png)` hoặc `.info` dirty → lại spawn PVR cho Android/Ios/WebGL;
  ghi `Android.pck/Ios.pck/WebGL.pck` vào `Cache/Atlas/<id>/`, đăng ký vào `DownloadDesc` + `RefPackages`.
- `packPckStrategies(historyCsv, K)`:
  - `followOldPck`: đọc `Temp/PackageHistory/last_<K>.prl.csv`. Record cũ mà item còn trong `m_pckDict`
    → giữ nguyên package UUID cũ (`inherit`); không còn → thử đóng lại, SHA1 khớp mới inherit,
    lệch/mất thì ghi reason `removed no refer` / `removed no resource`.
  - Còn lại gom theo pck-let, sort giảm dần theo size, chia dynamic/non-dynamic, cắt theo ngưỡng dung lượng
    (`je`), mỗi gói encode `UGCResourcePackageData` (dogzip tự chế hoặc VFS export)
    ghi `Cache/packages/<uuid>/{Server,Client,Android,Ios,WebGL,NotWebGL}` + `Ye()` băm/sha1,
    rồi mới công bố vào `DownloadDesc`/`RefPackages`.
  - `rewriteServerPackage`: gom mọi `Server` datas thành một package server duy nhất.
- `buildPreview`: chỉ khi được bật; chờ các preview task đã xếp hàng trong lúc visit.

### 8.2 Đầu ra theo `K`

`finalExport` luôn dựng `m_PackageInfo.buildData = {prebuildData (full), clientPrebuildData (client), downloadDesc}` trong RAM.
Ghi đĩa khác nhau:

| K                                   | File ghi                                                                                                                          | URL trong DownloadDesc                    | Nén                                                                                                                |
| ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `FERuntime` (Run preview)           | `Temp/Debug/FEUserLevelData.bytes` + bản `_Client` cùng thư mục                                                                   | file local được prefix `CacheServerUrl`   | `ContentData` gzip-sync nếu nhỏ hơn                                                                                |
| `prebuild`                          | `Temp/Prebuild/{FEUserLevelData.bytes, FEUserLevelData_Client.bytes, FEOpenRoomLocData.bytes, FEUserLevelData.meta, package.zip}` | giữ nguyên path tương đối trong `Cache/`  | từng `ContentData` gzip-sync; `package.zip` stream từng file trong DownloadDesc + `manifest.json {path,sha1,size}` |
| Còn lại (`release`/`ItemPackage`/…) | `Temp/Build/FEUserLevelData.bytes` (+ `_Client`), ItemBytes/Internal có thư mục riêng                                             | prefix `CacheServerUrl` (trừ ItemPackage) | như FERuntime                                                                                                      |

`package.zip` của prebuild stream file-by-file từ `Cache/` (không đọc cả zip vào RAM),
nhưng gzip của `ContentData` và encode protobuf là thao tác đồng bộ trên renderer. `[code]`

### 8.3 Cancel & tiến độ ở Build

- `CancelBuild()` chỉ đặt `isCanceled = true`; `_OnBuild` **reset về false ngay đầu**,
  và chỉ kiểm tra ở ranh giới giữa các exporter/span. Trong `resourceExport` không có điểm kiểm tra nào —
  PVR/`ImportFBX`/mesh-pack/zip/gzip đang chạy thì không dừng được, và tiến trình con không bao giờ bị kill (wrapper `execFile` không giữ handle).
  `CompileForBuild` cũng không bị cancel: nó chờ compile đang chạy rồi spawn compile mới.
- Tiến độ Build đi qua watcher có sector/weight. `resourceExport` tự báo theo công thức
  `visited + buildStep + cutTask*` trên mẫu số `collector.Total + meshCombineTotal + cutTaskList + 10`:
  mẫu số **tăng giữa chừng** (meshCombineTotal được gán lại khi có danh sách thật, cut task được thêm khi visit),
  tử số lại kẹp `buildStep` tối đa 9 — nên phần trăm có thể đi giật lùi trong một lần chạy. `_OnBuild` ép các mốc cứng
  0.1 → 0.9 → 0.95 → 1.0 quanh resource/final. `[code]`

## 9. Run — từ Build tới GameApp wasm

`RunGame` (bản editor trong `common~`, có bản sao trong debugView chunk):

1. Mở dialog watcher 2 sector (`RunGame_Build` weight 10, `RunGame_GameServer` weight 5/1).
2. `Build({type:"FERuntime", exportScene:true, progressCallback})` → ghi `Temp/Debug/FEUserLevelData.bytes` (mục 8.2).
3. `runServer`:
   - Remote GS: chỉ đặt địa chỉ `host:10004`, `SkipCreateRoom=false`.
   - Local + remote-debug-service: span `applyForServer` → `uploadGSResource`:
     mọi file `PlatformRequireMask & Server` trong DownloadDesc được upload lên CDN
     (lấy URL qua service, đặt tên `res<N>`), URL server trong desc được viết lại thành CDN,
     file client giữ prefix `CacheServerUrl`; đóng gói lại `UGCVersionControlData` từ
     **prebuildData (full)** + gzip; `ApplyForServer(bytes, {MapID, GameMode, FEDebugPlayerInfoList, breakpoints, tokens, …})`
     trả về `server_addr/match_id/secret/udp_mask`.
   - Local thuần: copy `Temp/Debug/FEUserLevelData.bytes` và dữ liệu `LD/` (scene/bin/navmesh)
     vào `LocalData/Server/SceneData/`, rồi khởi động game server local. `[code]`
4. `runClients`: tạo từng `Fe` client với
   `RuntimeDataUrl = CacheServerUrl + "Temp/Debug/FEUserLevelData.bytes"`, `MapID/GameMode/MatchId/secret/udp_mask/team`…
   Mở `gameview.html?clientid=…&runnerClient=…&RuntimeDataUrl=…&addr=…&matchid=…` (encode một chuỗi query rất dài),
   kèm additionalArguments `--project-url/--project-folder/--team-member-count` khi có project từ launcher.
   Sau khi cửa sổ sẵn sàng: `RenderProcessReady` rồi gửi IPC_INIT_UDPCLIENT_KEY `{secret, udp_mask}`.
5. Debug window (nếu bật): mở `debugView.html` — cửa sổ này tự `loadProject` read-only lần nữa (mục 5.7),
   tức là mỗi lần Run luôn có **hai** lần dựng cây GFile: editor (đang mở) và debugView.

### 9.1 GameApp wasm phía client

- JS chỉ đọc `clientid`/`runnerClient` từ query (và cài callback LocalDB lên Module).
  `RuntimeDataUrl` **không** được JS đọc — wasm tự parse `location.search`
  (`ParseQueryString`/`StartupConfigData`/`RuntimeDataUrl` trong metadata `.data`),
  với fallback hằng số `http://localhost:60001/Temp/Debug/FEUserLevelData.bytes` cũng nằm trong `.data`. `[strings]`
- Symbols cho thấy đường nạp trong wasm:
  `UGCMapRunner_LoadRuntimeData`, `UGCClientOnlyRuntimeDataBuilder_TryBuildFromVersionControlDataBytes`,
  `ManifestData_BuildDownloadDescList`, `StreamerFacade_LoadSceneAsyncFE`,
  `ResourceManager_LoadSceneABWithoutLoadingAssets`, và chuỗi
  `ResourceManager_UGC.CorAsyncLoadUGCAssetBundle … download/miss url`.
  Tức GameApp tải `FEUserLevelData.bytes` từ CacheServer, giải mã `DownloadDesc`,
  tải từng `.pck` theo URL (đã prefix CacheServer ở FERuntime) rồi load scene/entity. `[symbols][strings]`
- Mạng gameplay đi qua bridge `Module.JSUDP`: wasm gọi `window.OnCreateUDP(port)`;
  JS renderer tạo Node dgram socket thật, đóng gói nhận/gửi qua `dynCall_viiii/vii` vào heap wasm.
  JS nhận packet: join-accepted → setJoining, packet `KD` (match-ready, kèm kiểm tra version) → setReady,
  log/assert/match-end đi vào console và debug bridge. `[code]`
- LocalDB của game (DataStorage debug) là callback JS thuần: `GameApp_saveLocalDB` ghi
  `<project>/Temp/UGCDatabase/<name>-<clientIndex>.json`, đọc ngược khi wasm xin. `[code]`

### 9.2 EditorApp wasm phía editor (để đối chiếu)

- Nạp từ `EditorApp/Build/EditorApp.loader.js` (hoặc `UnityLoader.js` bản 2019 cạnh nó);
  shim `UnityLoader.instantiate(container, base)` tự suy `dataUrl/frameworkUrl/codeUrl/symbolsUrl`
  từ base và `streamingAssetsUrl = <LocalData/EditorApp>/StreamingAssets`, rồi gọi `createUnityInstance`.
- Bridge chung (module trong `common~E`, bản sao trong `gameview`):
  JS→wasm bằng `SendMessage("V2U", method, string|bytes)` — bytes đi qua
  `FELib.PrepareBytesParam` rồi wasm tự copy từ `HEAPU8` (`FillBytes/GetBytesLength`);
  string dài quá ngưỡng có đường `sendLargeMsg` cắt lát + `"done"`.
  Wasm→JS qua callback `Module.FELib.OnU2VMessage(type, bytes)` và `window.OnU2VMessage`:
  `UnityLoaded` mở ready, `ResponseData` resolve `Request(...)` theo `reqId`,
  `MapLoading` chỉ log. `Module.FEFileSystem.WriteFileSync` cho phép wasm ghi file thật qua Node fs.
- EditorApp là phía thực thi các request đắt của editor:
  `RequestGetMeshInfo`, `RequestGetConvexMeshFaces`, `RequestConvertLODV2`,
  `RequestBuildMeshPack`, `GetCombinedMeshFiles`, `RequestBoundingBox`,
  và nhận resource tăng dần bằng `UpdateResourceByData` / `UpdateAssetBundle(url)`. `[code][symbols]`

## 10. Publish / Upload và Build local

Có hai đường publish độc lập trong `editorview`, cộng với cụm Build local dùng chung Build service. Entry point thật (đối chiếu locale `fe_loc-en` của stock):

- Menu File **"Upload and Publish"** (`FE_52_GT_FILE_UPLOAD`, command `release_project_center`, phím tắt `key.editor.release`) → dialog `UploadToCenter` → mục 10.2. Đây là nút người dùng nhìn thấy; nó build rồi upload trong cùng một luồng, không tách thành "chỉ publish".
- Command `release_project` mở dialog Release cũ với `publishToCenter=false` → mục 10.1. Mục menu này bị gate bởi FEGameVar `DisplayReleaseSwitch` khi mở menu File. `[code]`

### 10.1 Direct (dialog Release cũ, `publishToCenter=false`)

Panel `xm` chạy tuần tự 5 hàm, mỗi hàm xong cộng đúng 20%:

```text
TryBuild -> UploadCustomResources -> GetUrl -> UploadCdn -> Report
```

- `TryBuild`: gọi Build service như mục 8 với `buildConfig/type = release`;
  progress của Build được chia đều vào 1/5 đầu.
- `UploadCustomResources`: lấy `prebuildData` từ `GetPackageInfo()`, encode
  `UGCVersionControlData`, upload từng file local trong DownloadDesc lên CDN
  (tên object = `md5(account)+slot+timestamp+name`), viết lại URL thành CDN.
- `GetUrl` / `UploadCdn` / `Report`: lấy URL upload, upload tuần tự
  export-settings/open-attributes/cover/screenshots, báo thành công.
- Cancel: nút hiện hộp xác nhận → `emitCancel` chỉ đặt cờ; vòng lặp chỉ kiểm tra
  cờ **trước mỗi hàm**. Đang chạy Build/upload thì không có gì dừng ngay;
  `onCancel` (khi panel bị đóng từ ngoài) mới abort request/upload-controller.
  Panel gốc chỉ có nút Cancel, không có nút thu nhỏ nào trong stock. `[code]`

### 10.2 Center upload — nút "Upload and Publish" (`BuildAndPublishToCenter`)

Dialog `UploadToCenter` (bước 2: nút "Upload project" / "Overwrite target")
gọi `BuildAndPublishToCenterFromEditor(projectId?)`, tức là prepare
(main scene + bind/check words + update check) rồi mới vào luồng dưới đây.

Đi qua `WrapTransaction("publishCenter")`:

1. `Build` (weight mặc định 1) với `buildSource="publish"`, `type="release"`.
   Nút X lúc này đã nối thật: `onCancel = () => buildService.CancelBuild()` (vẫn chỉ là cờ, mục 8.3).
2. Nếu server switch `PublishWithCoreFiles` bật: sector phụ `ZipProj` (weight 0.1) —
   `ZipAllProjectFiles().generateAsync({type:"nodebuffer", compression:"DEFLATE", level:9}, cb)`
   báo theo `percent` của JSZip; callback cancel trả sentinel nhưng không có gì interrupt được vòng nén.
   Zip vượt trần (mặc định 100MB, switch có thể đổi) thì bỏ qua trường `project_settings`.
3. Duyệt DownloadDesc: file local nào cũng được upload làm custom resource
   (`res<N>`, đọc đồng bộ `ReadFile`) và URL viết lại thành CDN;
   metadata lấy ở span `meta`, thời lượng zip được đo riêng.
4. Encode full + client `UGCVersionControlData` (gzip nếu nhỏ hơn), ghi
   `Temp/Release/FEUserLevelData{,_Client}.bytes`, tính MD5/length vào metadata,
   upload song song qua bộ gom `H.jC` (tiến độ poll 30ms), cuối cùng
   `report_upload_success`. `[code]`

### 10.3 Build local (cùng Build service, không upload)

Tất cả đều vào `Build` → `_OnBuild` (mục 8), chỉ khác `type`/`buildConfig`:

| Entry                                    | Handler              | `type`                                                                                       | Đầu ra chính                                                                                      |
| ---------------------------------------- | -------------------- | -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| File → Build Settings (`build_settings`) | dialog `handleBuild` | Regular Build → `build`; Pre-release package → `prebuild`; Unit test build → `unittestBuild` | theo `type` bên dưới; kèm package rule (`last_build`/choose file/rebuild) và cờ log debug/release |
| Command `build_project`                  | `BuildWithDialog`    | `build` (release)                                                                            | `Temp/Build/FEUserLevelData.bytes` (+ `_Client`)                                                  |
| Command `prepackage_project` / `_debug`  | `Build` trực tiếp    | `prebuild` (release/debug)                                                                   | `Temp/Prebuild/` gồm `package.zip` (mục 8.2)                                                      |
| Command `build_unittest`                 | `BuildWithDialog`    | `unittestBuild` (debug)                                                                      | output theo nhánh unittest trong `_OnBuild`                                                       |
| IPC `ipc.build`                          | `BuildWithDialog()`  | (không truyền params)                                                                        | dùng chung đường trên                                                                             |

Lưu ý: `finalExport` luôn dựng cả hai bản full/client trong RAM trước khi ghi đĩa;
phần zip của prebuild stream từng file trong `DownloadDesc` từ `Cache/` thay vì đọc cả gói vào RAM,
nhưng encode protobuf + gzip `ContentData` vẫn là thao tác đồng bộ trên renderer. `[code]`

## 11. Ánh xạ pain point → cơ chế đã xác minh

| Cảm giác                                            | Cơ chế trong code                                                                                                                                                                                                                                                                         |
| --------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Mở project có cache vẫn lâu, scale theo số asset    | llf vẫn `importSingle` từng file qua một mutex toàn cục; `ve()` chỉ đắp trước phần prepare của 3 loại có hook. FBX còn phải parse/stringify `.meta` khổng lồ (manifest xương) ở mỗi lần tính fingerprint.                                                                                 |
| Chưa có cache/meta thì rebuild rất lâu              | Không `Temp/ProjectCache` → llf thoát ngay, `ve()` không chạy; `importFolder` convert tuần tự từng file trong mutex: FBX = ImportFBX + Mesh2Collider mỗi mesh, texture = PVR từng file, audio = ImportAudio từng file.                                                                    |
| Đang chạy editor mà thỉnh thoảng đứng hình vài giây | Xoá/đổi `.meta` (hoặc file mới) khiến `Meta.Create` rỗng → gán fileId mới + `Save` đồng bộ **ngay trong mutex**, cộng thêm handler ghi meta lần nữa sau convert. Cache theo fileId cũ bị orphan hoàn toàn.                                                                                |
| GIF/FAB warm vẫn convert lại                        | Không có `onPrepareImport`: GIF trích frame + đóng atlas lại; FAB đọc+JSZip toàn bộ zip trước cả cache-check. `__infoMd5` quyết định atlas không persist được vì serializer loại key `__*`.                                                                                               |
| Run lâu dù compiler đã nhanh                        | `exportFCG` chỉ là một span; `resourceExport` (visit 2 lượt + meshCombine qua EditorApp + PVR-ensure + atlas + strategy ghi `.pck`) và `finalExport` encode/gzip đồng bộ chiếm phần còn lại. Sau đó GameApp tải lại toàn bộ qua CacheServer, và debugView dựng lại cây read-only lần hai. |
| Publish: X khựng, % chạy ngược, không thu nhỏ được  | Stock chỉ có nút Cancel (hộp xác nhận) ở panel direct; cancel Build là cờ chỉ kiểm ở ranh giới span, tiến trình con (`fccompile`/PVR/ImportFBX) không bị kill; tiến độ resource có mẫu số tăng giữa chừng nên % có thể giật lùi, panel direct lại chia đều 20%/hàm.                       |
| Build zip/Prebuild lâu                              | Prebuild: encode full+client, gzip-sync `ContentData`, stream từng file cache vào `package.zip` + băm SHA1/MD5. Center publish: thêm JSZip DEFLATE level 9 toàn project (khi switch bật) và đọc đồng bộ từng custom resource để upload.                                                   |

Số lượng thật trên máy này (đếm 2026-12-31): DigAPet 276 FBX / 643 PNG / 2 GIF;
Steal-An-Egg 797 FBX / 639 PNG / 19 GIF / 17 FAB; PlantsVsZombiesFCC 247 FBX / 781 PNG / 2 GIF / 2 FAB.
Mọi đường đi trên đều tuyến tính theo các số này. `[file]`

## 12. Heap patch cũ — phạm vi retired lần này

Đã retire trong catalog (`status: retired` + gỡ khỏi selection, cả hai phía v1/v2):

```text
io-load-yields, io-fab-cache-skip, io-purge-fast          (từng production)
io-fab-prepare, io-gif-cache-hit, io-import-prepass,
io-library-skip-extract, io-llf-parallel-validate,
io-ve-concurrency                                          (từng trial)
trial-lifecycle-timing                                     (probe Phase 12)
```

Ba spec đã retired từ trước giữ nguyên: `io-load-snapshot`, `io-load-restore`, `io-prepare-persist`.

Lưu ý phạm vi: runtime `_patchmods` (`compile-dedupe`, `cache-uptodate`, …) là deployable
riêng, **không** nằm trong đợt retire catalog này và phải được audit riêng trước khi dựa vào bất cứ module nào.
Các spec ngoài luồng load/import (loader, publish-route, UX…) giữ nguyên trạng — chúng không phải design authority cho luồng mới, chỉ là thứ đang chạy.

## 13. Nguyên tắc can thiệp (rút từ bằng chứng trên)

1. **Không bypass `_importSingle`.** Song song hoá chỉ phần stateless
   (stat/fingerprint/convert/cache-check qua đúng các hook stock đã thiết kế);
   việc dựng GFile, `onInit`, đăng ký vào cây và `CREATE` vẫn qua đường stock, giữ thứ tự.
2. **Cache verdict mới không key bằng mtime một mình.** Phải gồm fingerprint nguồn,
   phiên bản converter/handler, và inventory output thật; nghi ngờ → rơi về stock verbatim.
   Nhớ rằng `CheckCacheUpToDate` hiện tại _xoá_ cache khi lệch — patch mới không được nhân đôi side-effect này.
3. **Probe trước, patch sau.** Mọi can thiệp mới bắt đầu bằng observer read-only
   qua `_patchmods` (log/thời gian/tham số), đo trên stock hiện tại ở 4 trạng thái:
   warm, không `Temp`, không `Cache`, không `.meta`.
4. **Cổng nghiệm thu 3 lớp**, thiếu lớp nào cũng không promote:
   (a) cây GFile/import quyết định không đổi theo đếm, (b) bundle diff trên
   `FEUserLevelData.bytes` (full+client) và inventory `Cache/packages/*.pck`,
   (c) gameview chạy thật: material/texture binding và transform của mẫu không trắng/sai vị trí.
5. **Wasm là consumer, không phải bề mặt sửa.** Can thiệp nằm ở JS editor/common chunk,
   tiến trình convert con và file cache; wasm chỉ đóng vai trò đối tượng kiểm chứng.
6. Tài liệu sống là file này + engram topic `editor-flow/recon`;
   cập nhật cả hai trong cùng thay đổi, kèm hash stock đã recon.

## 14. Lát cắt đo warm-open DigAPet + Steal-An-Egg (2026-12-31)

Observer read-only `import-observer` (sentinel-gated, đã tắt sentinel sau các lát này)
đo một lần mở warm cho mỗi project trên stock `1.20.4830487` đang cài thật.
**Nền đo:** mọi số ở mục này chạy trên app.asar đang cài kèm `_patchmods` deploy thật
(`compile-dedupe` Tier-1 và `cache-uptodate` mtime fast-path đang active lúc đo), không phải
stock trần — manifest deploy == bản trong repo sau chuẩn hoá CRLF. Audit sâu ngày
2026-12-31 (mục 15.5) cho thấy `compile-dedupe` đóng góp 0 memo-hit/0 coalesce nên
nền đo này thực chất là stock ở đường compile; module đã được retire khỏi manifest
ngay sau đó. `cache-uptodate` vẫn active (đã vá cứng; lát A/B một-module ở
cuối mục 14 đã tách phần ảnh hưởng của nó — không cần `DISABLE` toàn bộ vì
nút đó cũng tắt observer). `[obs]`
Lưu ý mốc `ve` trong hai lần đo này: bản observer lúc đó chốt mốc ở progress llf
`0.299`, tức khoảng nửa đầu của `ve()` theo số ứng viên; phần còn lại của `ve()`
nằm trong con số "loop". Bản observer hiện tại đã sửa mốc thành `0.599`
(đúng ranh giới `ve()` → vòng llf trong cách stock map progress 0..0.6 / 0.6..1).

| Pha                                                    | DigAPet                  | Steal-An-Egg        |
| ------------------------------------------------------ | ------------------------ | ------------------- |
| `LoadProject` (gồm postLoad/save)                      | 30,46 s                  | 54,42 s             |
| `loadProject`                                          | 27,53 s                  | 50,66 s             |
| `loadLastExistingFiles`                                | 19,29 s                  | 41,05 s             |
| trong đó tới mốc ~nửa `ve()`                           | 5,17 s                   | 0,78 s              |
| phần còn lại của llf (nửa sau `ve()` + vòng lặp)       | 14,12 s                  | 40,27 s             |
| `loadLibrary` ×7 (cộng dồn)                            | 1,09 s (max 0,72 s)      | 1,01 s (max 0,65 s) |
| Editor compile sau khi load (`fccompile_external.exe`) | 3,72 s (+2 spawn `-ver`) | 1,39 s              |

Phân bổ theo `_importSingle` (inner, đã gồm cả early-return lúc `importFolder` duyệt lại cây):

- FBX: 552 lần gọi, inner tổng ~0,98 s; PNG: 1288 lần, ~0,82 s (max 3 ms — cache-hit thật);
  GIF: 2 file thật nhưng 4 lần gọi, inner ~0,73 s (FeverTimeGIF 549 ms, ShopCat 177 ms);
  particles: 28 lần ~0,42 s (4 file >65 ms); còn lại mỗi loại <0,1 s.
- `Meta.Save` chỉ phát sinh 2 lần (đúng 2 GIF) trong lần mở warm này;
  `CheckCacheUpToDate` 17 lần / 10 ms. Spawn chặn luồng: **0** cho FBX/texture chính.
  Bốn spawn `PVRTexToolCLI.exe` (tổng duration 26,4 s cộng dồn) là convert
  `webgl-noresize` fire-and-forget của texture import — chạy nền song song,
  không chặn pha open (2 spawn dài ~11 s cho 2 texture thiếu biến thể này).
- Gửi sang EditorApp: `RegisterResource` ×4607, `UpdateResourceByData` ×1568 (~2,7 MB payload).

Kết luận của lát DigAPet: warm-open chậm chủ yếu vì **chi phí cố định theo file**
trong vòng llf (~2500 file: stat + `Meta.Create` parse JSON + fingerprint serialize meta —
FBX mang cả manifest xương trong `.meta`) và `ve()` lặp lại các bước đó cho ứng viên,
chứ không phải convert. `importFolder` sau llf đi lại toàn bộ cây nhưng hầu hết là early-return.
Tổng thời gian các pha con trong observer có double-count lồng nhau
(`importFolder` đệ quy), nên chỉ dùng số pha gốc (llf/loadProject/LoadProject) làm mốc tường.

Steal-An-Egg warm-open (cùng observer, `Temp/` và `Cache/` còn nguyên):

- GIF là thủ phạm áp đảo: 19 file GIF thật, mỗi file convert lại trong llf
  (trích frame + đóng atlas), inner tổng ~25,9 s, từng file 0,50–2,22 s,
  `Meta.Save` đúng 19 lần (mỗi GIF một lần). FBX 797 file / PNG 640 file đều cache-hit:
  inner tổng chỉ ~4,2 s / ~2,0 s cho cả hai lượt llf+importFolder (max 25–29 ms).
- 19 spawn `PVRTexToolCLI.exe` dài hạn đóng gói cùng một giây ngay sau `LoadProject`:
  đó là các convert `merged_image.pvr` của 19 atlas GIF chạy fire-and-forget
  (`Y(...)` không await) — duration ghi nhận gồm cả thời gian callback xếp hàng
  khi event loop bị vòng llf chặn, nên không đọc như thời gian CPU thuần của tiến trình.
- `CheckCacheUpToDate` chỉ 25 lần / 14 ms; `loadLibrary` ×7 tổng 1,01 s.
- Gửi sang EditorApp: `RegisterResource` ×4607, `UpdateResourceByData` ×5889 (~3,6 MB).

Tức là hai project chậm vì hai lý do khác nhau cùng trong llf: DigAPet thiên về
chi phí cố định theo file + `ve()` nửa đầu kéo dài bởi vài texture prepare đắt,
còn Steal-An-Egg thiên về **GIF convert lại mỗi lần mở** (không có `onPrepareImport`,
không tín hiệu persist nào để bỏ qua — mục 5.4).

DigAPet không-Temp (đo ngay sau đó, `Cache/` + `.meta` còn nguyên, chỉ mất `Temp/`),
rồi warm lặp lại lần hai ngay sau khi `Temp/` được dựng lại:

- Không-Temp: `LoadProject` **12,41 s** — `llf` thoát ngay trong 16 ms vì
  `projectFiles` rỗng, toàn bộ cây đi qua đúng một lượt `importFolder` mà các handler
  đều cache-hit (FBX 276 file inner ~0,66 s; PNG 644 file ~2,14 s gồm một texture
  518 ms ở ProjectSettings; GIF vẫn convert lại 2 file ~0,90 s; `Meta.Save` ×2).
  `loadLibrary` ×7 tổng 0,96 s; compile sau load 1,79 s.
- Warm lần hai (observer đã dùng mốc `ve()` đúng 0.599): `LoadProject` **12,53 s** —
  `llf` 6,01 s, tách đúng thành `ve()` 1,05 s + vòng lặp 4,97 s; `loadProject` 10,06 s;
  compile sau load 1,67 s. Đếm file giống hệt lần warm đầu (PNG 1288 = 644×2 lượt,
  FBX 552 = 276×2), inner cũng tương đương.
- Vậy kết luận "không-Temp nhanh hơn" của một mẫu-mỗi-trạng-thái **không đứng vững**:
  lần warm đầu (30,46 s) bị thổi phồng bởi vài texture phải convert thật ngay trong
  `ve()` (spawn PVR 4,47 s + 60 ms trước khi llf kết thúc) — hệ quả của đợt churn
  `Cache` ngày 30/12 — chứ không phải chi phí cố định của đường warm. Trên cache đã
  ổn định, warm và không-Temp ngang nhau (~12,5 s), và `ve()` thật chỉ ~1 s; phần
  còn lại của llf là vòng lặp tuần tự qua mutex.

Steal-An-Egg không-Temp (`Cache/` + `.meta` còn nguyên, chỉ mất `Temp/`):

- `LoadProject` **33,37 s** (so với warm 54,42 s): `llf` thoát ngay trong ~10 ms,
  một lượt `importFolder` duy nhất. GIF vẫn là chi phí chính: 19 file convert lại
  trong lượt này, inner tổng ~15,1 s (từng file 0,31–1,54 s, `Meta.Save` ×19);
  FBX 797 file cache-hit inner ~2,8 s; PNG 640 file ~3,0 s (gồm một texture
  ProjectSettings convert thật 1,44 s). `loadLibrary` ×7 tổng 1,55 s.
- 19 spawn PVR `merged_image.pvr` của các atlas GIF lại đóng gói cùng một giây
  ngay sau `LoadProject` (fire-and-forget như đường warm) — chi phí CPU thật của
  chúng tranh chấp nền với vòng import nhưng không nằm trong mốc tường của open.

DigAPet không-Cache (`Temp/` + `.meta` còn nguyên, chỉ mất `Cache/`, đo trên bản clone):

- `LoadProject` **101,68 s**: `llf` 95,26 s = `ve()` convert lạnh **87,70 s**
  (mốc 0.599 đúng) + vòng lặp import sau đó 7,56 s; `loadProject` 98,96 s;
  compile sau load 2,00 s. Toàn bộ spawn đều thành công và `Cache/` được dựng lại:
  `ImportFBX.exe` ×276, `Mesh2ColliderMesh.exe` ×306, `PVRTexToolCLI.exe` ×1370
  (mỗi texture cả hai biến thể WebGL + webgl-noresize), `ImportAudio.exe` ×17.
- Sau `ve()`, vòng llf chỉ còn cache-hit rẻ (PNG inner tổng ~2,6 s cho cả hai lượt,
  FBX ~1,3 s) — tức đường cold này trả gần hết chi phí convert một lần trong `ve()`
  bằng pool 4 worker, rồi dùng lại kết quả đó khi import. `Meta.Save` ×589
  (FBX ghi manifest vào meta), `SaveCacheInfo` ×311 tổng 2,41 s.
- Đây là cold-convert thật ở quy mô DigAPet (276 FBX / 644 PNG): ~7× thời gian
  warm cùng project. Suy ra cold thật của Steal-An-Egg (797 FBX / 640 PNG / 19 GIF)
  sẽ ở cỡ vài phút, phần lớn vẫn nằm trong `ve()`.

Hai lần Run trên DigAPet (người dùng bấm Run hai lần liên tiếp trên cùng cửa sổ
vừa đo ở trên; observer đã gắn thêm hook WrapSpan/WrapTransaction của Sentry):

| Span                                  | Run 1 (cold)    | Run 2 (warm)    |
| ------------------------------------- | --------------- | --------------- |
| `tx:build`                            | 179,22 s        | 10,57 s         |
| `exportFCG` (compile 1,54 s / 0,31 s) | 3,14 s          | 2,13 s          |
| `resourceExport`                      | **173,49 s**    | 5,40 s          |
| └ `visit` (lượt 1)                    | 126,75 s        | 2,04 s          |
| └ `atlas`                             | 43,79 s         | 0,89 s          |
| └ `strategy`                          | 2,74 s          | 2,32 s          |
| `finalExport`                         | 2,28 s          | 2,48 s          |
| `uploadGSResource` + `applyForServer` | 1,51 s + 2,68 s | 1,48 s + 2,60 s |

- Run 1 "cold" không phải do compiler: `Cache/` lúc đó mới có biến thể WebGL
  (từ lát không-Cache), nên `visit` phải spawn PVR cho Android (ETC2) và iOS (ASTC)
  cho toàn bộ texture — ~977 spawn PVR trong visit/atlas, thực thi gần tuần tự
  theo từng resource (vòng `visitResources` await từng `pacPcklet`).
  Đây là chi phí cold thật của đường Build: mọi platform-variant chưa có trong
  cache đều được trả một lần ở Run đầu tiên, không phải lúc open.
- Run 2 (warm) cùng cây + cache đầy đủ platform: còn 10,57 s, trong đó
  `strategy` (ghi `.pck` + SHA1) 2,32 s và `finalExport` (encode+gzip đồng bộ) 2,48 s
  là hai cục lớn nhất; compile chỉ 0,31 s nhờ L3.
- Cửa sổ gameview xuất hiện ngay sau `applyForServer` ở cả hai lần
  (spansInstalled 04:27:02 và 04:29:13 UTC). Phần nạp bên trong GameApp wasm
  (tải `FEUserLevelData` + `.pck` qua CacheServer) chưa tách được bằng observer
  JS hiện tại. Không thấy cửa sổ debugView trong log của hai lần này.

Hai lần Run DigAPet liên tiếp ngay sau đó, observer đã gắn thêm thu
resource-timing ở cửa sổ game (mốc `start` dưới đây là thời gian tương đối từ
navigation của gameview; transfer báo 0 do cross-origin nên chỉ dùng duration):

|                                                     | Run 1 (kẹt 0%, không load)                                                                                   | Run 2 (chạy được)                                                                                          |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| `tx:build` phía editor                              | 43,11 s (`resourceExport` 32,67 s: `visit` 21,89 s, `atlas` 6,97 s, `strategy` 3,74 s; `finalExport` 5,58 s) | 12,01 s (`resourceExport` 6,32 s: `visit` 3,14 s, `atlas` 0,86 s, `strategy` 2,26 s; `finalExport` 4,08 s) |
| `uploadGSResource` + `applyForServer`               | 2,80 s + 4,20 s                                                                                              | 1,51 s + 2,61 s                                                                                            |
| `FEUserLevelData.bytes`                             | bắt đầu 9043 ms, duration 13 ms                                                                              | bắt đầu 9574 ms, duration 13 ms                                                                            |
| Batch package đầu tiên sau đó                       | bắt đầu ~12948 ms: 9 Atlas `.pck` (max 55 ms) + 16 gói `/packages/`; 3 gói lớn 2,68–2,70 s → xong ~15647 ms  | bắt đầu ~12696 ms: 9 Atlas `.pck` (max 32 ms) + 16 gói; 3 gói lớn 2,08–2,10 s → xong ~14801 ms             |
| Khoảng trống FE → batch package                     | 3,91 s                                                                                                       | 3,12 s                                                                                                     |
| Giao thông phiên (`OnRecvMessage`) sau khi tải xong | chỉ heartbeat: +1 tin 20 byte/5 s, dừng ở 43 tin / 1016 byte sau ~185 s                                      | bùng nổ ngay: 1217 tin / 437608 byte ở agg 04:49:10Z, 4845 tin vài giây sau đó                             |

Tức là lần kẹt 0% **không** nằm ở khâu tải bundle: `FEUserLevelData` và toàn bộ
package đã tải xong trong ~15,6 s từ mốc navigation của cửa sổ game, nhưng phiên
không tiến tới trạng thái match/scene (chỉ có heartbeat). Lần chạy được có cùng
hình dạng tải (boot wasm tới request dữ liệu đầu ~9,0–9,6 s, batch package kết
thúc ~2,1–2,7 s sau khi bắt đầu, ba gói `/packages/` lớn chiếm gần hết khoảng đó,
còn Atlas `.pck` tự nó rất nhanh) rồi giao thông phiên bùng nổ trong vài giây.
Nguyên nhân lần kẹt chưa được chứng minh bởi log này (ứng viên: đua trạng thái
tạo phòng/join giữa GS và client) — chỉ kết luận được điểm nghẽn nằm sau khâu tải,
trước match-ready. Chênh lệch `visit` 21,89 s → 3,14 s giữa hai lần build cũng
chưa có nguyên nhân chốt: spawn PVR hoàn tất trong cửa sổ build Run 1 chỉ có
6 lượt (~7,9 s cộng dồn), không khớp hết phần chênh.

Build local đo qua tool MCP `game-build` (`facade.ipc.build` → `Build({buildConfig: "release", type: "build"})`, cùng đường với command `build_project`, không upload) trên DigAPet vừa mở lại (LoadProject 14,11 s):

|                                        | Build 1 (qua MCP)                                                            | Build 2 (ngay sau đó)                                      |
| -------------------------------------- | ---------------------------------------------------------------------------- | ---------------------------------------------------------- |
| Tường phía shell                       | 72 s                                                                         | 123 s                                                      |
| `tx:build`                             | 60,28 s                                                                      | 48,37 s                                                    |
| `compile` (spawn `fccompile_external`) | 36,80 s (36,76 s, argc=12, có `-c`)                                          | 38,74 s (38,70 s, argc=12, có `-c`)                        |
| `resourceExport`                       | 13,83 s (`visit` 3,94 s, `atlas` 5,83 s, `strategy` 4,01 s)                  | 5,22 s (`visit` 2,14 s, `atlas` 0,75 s, `strategy` 2,32 s) |
| `finalExport`                          | 4,69 s                                                                       | 2,75 s                                                     |
| Output                                 | `Temp/Build/FEUserLevelData.bytes` 2.473.167 byte (+ `_Client` 722.146 byte) | 2.472.696 byte (+ 721.632 byte), mtime đổi mỗi lượt        |

- Phần chậm ổn định là compile: cờ `-c` ("collect" theo `fccompile_external.exe -h`)
  chỉ đi kèm đường release/prebuild — trong `_OnBuild`, `n = f || prebuild`
  (`f` = buildConfig chứa "release") rồi `Export(e, n)` → `CompileForBuild` →
  `CompileInternal` thêm `-c` khi `n` đúng, đồng thời bỏ `-d` (debug) khi release.
  Mọi spawn argc=12 trước đó (post-load và Run debug, không `-c`) chỉ 0,27–1,94 s.
  Tức Build release trả full-collect mỗi lần (~37–39 s cả hai lượt liên tiếp),
  không hưởng incremental như Run. `[code]` `[obs]`
- Bất thường lượt 2: khoảng 85 s trước `tx:build`, renderer không đáp ứng
  (agg gaps 52,0 s + 38,2 s). Khối đầu (~47 s) bắt đầu trước khi lệnh MCP tới
  renderer chừng 10 s nên không thể do chính lệnh Build này; khối sau (38,2 s)
  kết thúc ngay trước `tx:build` và khớp đoạn đồng bộ trước `_OnBuild` trong
  `Build()` (SaveProject). Lượt 1 đoạn này chỉ ~11 s và agg chảy bình thường.
  Chưa chốt nguyên nhân — cần đo lại khi máy rảnh. `[obs]`
  Upload & Publish center thật (người dùng bấm trên DigAPet đang mở):

- `tx:publishCenter` **159,10 s**, kết thúc đúng mốc log release
  `FE_54_HZY_RELEASE_SUCCESS` (05:51:16Z). Tách theo span: `build` 58,69 s
  (`tx:build` 58,06 s: `compile` có `-c` 42,49 s, `resourceExport` 10,21 s gồm
  `visit` 3,00 s / `atlas` 1,09 s / `strategy` 3,25 s / `buildPreview` 2,84 s,
  `finalExport` 4,13 s), `zipprojectss` 21,97 s (JSZip DEFLATE level 9, sector
  `ZipProj` của mục 10.2), `meta` 1,70 s, `get_upload_url` 3,62 s, `upload`
  28,15 s, `report_success` 0,15 s.
- Khoảng **không nằm trong span nào** chiếm ~44,5 s (28% tx): build→zip 10,7 s,
  meta→get_upload_url 6,4 s, get_upload_url→upload 27,5 s. Chưa gắn tên; ứng viên
  theo code mục 10.2 là chuẩn bị sector và đọc đồng bộ custom resource trước khi
  vào span upload. Cần instrument sâu hơn nếu muốn tách tiếp.
- File ghi ra: `Temp/Build/FEUserLevelData.bytes` 2.472.542 byte (12:49) và
  `Temp/Release/FEUserLevelData{,_Client}.bytes` 2.476.544 / 726.087 byte (12:50).

Build ra package (Prebuild, ngay sau đó):

- `tx:build` **140,03 s**: `compile` có `-c` 58,98 s (spawn argc=13, thừa một arg
  so với các đường còn lại, chưa xác định), `exportFCG` 63,99 s,
  `resourceExport` 52,83 s (`visit` **45,25 s**, `atlas` 3,28 s, `strategy`
  4,26 s), `finalExport` 22,49 s.
- Output: `Temp/Prebuild/package.zip` 63.669.067 byte, mtime 12:54 khớp cuối
  `finalExport`; `FEUserLevelData.bytes` cùng thư mục 2.471.761 byte.
- Hai điểm chưa chốt nguyên nhân: `visit` 45,25 s nhưng không có spawn PVR nào
  trong toàn bộ cửa sổ này (không giống cold-Run trước đây), và `finalExport`
  22,49 s so với 4,13 s ở publish — phần đóng `package.zip` + hash của prebuild
  (mục 8.2) nằm trong span này theo code, nhưng chưa tách riêng được.

Đo A/B `cache-uptodate` (2026-12-31, toggle đúng một entry ở manifest deploy,
mỗi lượt một cửa sổ editorview mới; repo manifest không đổi):

|                         | ON#1                 | OFF (stock)           | ON#2                 |
| ----------------------- | -------------------- | --------------------- | -------------------- |
| `LoadProject`           | 9,14 s               | 19,43 s               | 14,63 s              |
| `llf` (`ve()` + loop)   | 4,41 s (0,93 + 3,48) | 12,30 s (6,07 + 6,23) | 6,87 s (1,11 + 5,76) |
| `checkCache` 17 lần     | 2,8 ms               | 18,4 ms (hash thật)   | 3,2 ms               |
| `saveCacheInfo`         | 0                    | 17 (50,7 ms)          | 0                    |
| `ImportAudio.exe` spawn | 0                    | ×17 (20,7 s cộng dồn) | 0                    |
| `Meta.Save`             | 2                    | 19                    | 2                    |

Cơ chế: stock `CheckCacheUpToDate` khớp-hash lệch trên cả 17 snapshot audio nên
xoá cache, ghi lại `.info` và spawn reconvert mỗi lần mở warm; fast-path (mtime +
outputs tồn tại size > 0 + `snap.path` khớp) trả true sau ~3 ms. Tradeoff đã ghi
ở đầu module: sửa nội dung mà giữ nguyên mtime sẽ không bị phát hiện (chấp nhận
như static patch tiền thân; các check cứng mới chặn snapshot rỗng, output cụt,
path lệch). Thời gian tường ON dao động 9,1–14,6 s giữa hai lượt (PVR
fire-and-forget + tải máy), nhưng `ve()`/`saveCacheInfo`/spawn nhất quán ở cả hai
lượt ON. Kết luận: **giữ module active**. `[obs]`

Trial `gif-prepare-trial` trên Steal-An-Egg (2026-12-31, sentinel-gated, mặc định
dormant): bọc `onImport` của desc GIF và ép đối số thứ tư (cổng prepare) thành
true khi `Cache/Gif/<fileId>/source.gif` cùng size và không cũ hơn file gif.
Lưu ý cơ chế đã sửa so với giả thuyết đầu: `_importSingle` truyền `readOnly` vào
đúng cổng đó và kết quả `onPrepareImport` đi vào đối số thứ năm mà handler GIF bỏ
qua, nên đăng ký hook không có tác dụng — điểm chặn hiệu lực là `onImport`.
Root project lấy từ capture `_importSingle` (`meta.path` rỗng lúc import, đã đo
19/19 miss `no-meta-path` ở bản đầu). Kết quả mở warm: **19/19 hit**, gif inner
575 ms (OFF cùng ngày 10.525 ms), `Meta.Save` 0 (OFF 19), `LoadProject` 21,38 s
(OFF 28,01 s; `ve()` dao động theo `Temp/ProjectCache` nên chỉ đọc gif
inner/metaSave làm tín hiệu). Chưa qua được cổng bundle-diff + gameview vì Run
treo ở điểm dưới đây (cả ON lẫn OFF). `[obs]`

Run Steal-An-Egg treo ở combine (cả hai phía A/B): `exportFCG` xong sau 2,87 s
(`fccompile` exit 0), rồi `exportMainScene` gửi đúng một `RequestCombineMesh`
tới EditorApp và không bao giờ qua span — quan sát 75 s ở lượt OFF và hơn 6 phút
ở lượt ON, `Temp/Debug` không được tạo, `debug-session-status` báo không chạy.
Bridge `unityModule.Request()` không có timeout nên promise treo vô hạn và UI
đứng ở 0% (progress chỉ nhích ở `resourceExport`). DigAPet cùng đường chỉ mất
68–117 ms cho `exportMainScene`. Kết luận: trial GIF vô can (OFF treo y hệt, log
trial không tăng dòng); điểm treo nằm trong handler combine của EditorApp với
scene này (1109 entity, có prefab/UI lỗi tham chiếu và texture thiếu file). Lượt
instrument sau đó (observer ghi `unityRequest`/`unityResponse`): `RequestLoadScene`
(reqId 1) vẫn trả lời sau 8760 ms nên đường response sống; `RequestCombineMesh`
(reqId 2) gửi lúc 07:51:26Z với parent là root scene `hq9GR7ne` ("StealAnEgg"),
objects đúng 1 entity `iEmw8gGp` ("Decorations"), blacklist 46 entity con,
payload 564 byte — và không có response trong 75 s quan sát. Tức EditorApp không
trả lời riêng request combine cho cây Decorations; nguyên nhân con (mesh của một
entity con chưa đăng ký xong vs handler chờ điều kiện không bao giờ tới) nằm phía
wasm, ngoài tầm observer JS vì `HandleUnityLog` của bridge là hàm rỗng. Trial
`combine-timeout-trial` (sentinel-gated, binding qua DI `reserved.mod.scene`)
đã chạy thật trên Steal-An-Egg: quá 15.000 ms không response thì fallback export
46 entity blacklist theo từng entity — `exportMainScene` qua ở 15.115 s, build
khép kín (`tx:build` 229,9 s, trong đó `visit` 86,0 s + `atlas` 118,9 s là chi
phí tài nguyên thật của project), gameview vào match và chụp màn hình tại điểm
spawn cho thấy cây Decorations (hàng rào quanh base) còn nguyên. Module giữ
dormant mặc định: fallback bỏ đối tượng đã combine theo thiết kế nên chưa
promote nếu chưa có bundle-diff đầy đủ so với bản EditorApp trả lời đúng. `[obs]`

Hai lượt Run warm tiếp theo trên Steal-An-Egg (cùng combine trial) tách bạch
chi phí cold với chi phí lặp lại mỗi lần build:

| Span (s)         | Cold#1 | Warm#2 (GIF OFF) | Warm#3 (GIF ON) |
| ---------------- | ------ | ---------------- | --------------- |
| `tx:build`       | 229,9  | 110,7            | 46,8            |
| `visit`          | 86,0   | 18,5 (0 spawn)   | 17,0 (0 spawn)  |
| `atlas`          | 118,9  | 68,2             | 4,5 (0 spawn)   |
| `resourceExport` | 208,0  | 88,8             | 24,2            |

- Cold#1 trả platform-variant Android/iOS cho 392 texture (`pacPcklet` await
  tuần tự từng resource): PVR_etc2 ×392 / 68,4 s + PVR ×392 / 46,5 s. Warm#2
  không còn spawn nào ở `visit` — đây là chi phí một lần, không phải mỗi lần Run.
- `atlas` warm#2 vẫn còn 68,2 s: đúng 15 atlas bị viết lại `merged_image.png`
  và convert lại cả 3 platform (45 lượt PVR, ETC2 chiếm 54,7 s). Cả 15 đều chứa
  sprite là frame GIF trích cache (`externalSourcePath` = `Cache/Gif/.../frames`);
  fingerprint gồm mtime nên việc stock trích lại frame mỗi lần mở làm sprite
  lệch `md5Info` → atlas dirty → rebuild + convert tuần tự theo từng atlas.
  Warm#3 bật `gif-prepare-trial`: frame không bị viết lại, `atlas` tụt xuống
  4,5 s với 0 spawn. Tức trial GIF sửa cả đường atlas, không chỉ đường open.
- Cổng nghiệm thu còn dang dở: inventory `Cache/Gif` giống hệt giữa warm#2 và
  warm#3, ảnh gameview ở điểm spawn bình thường cả hai lượt, nhưng bundle
  `FEUserLevelData` không byte-deterministic giữa các lần build stock với nhau
  (sha khác nhau cả ở hai lượt GIF OFF) nên sha-diff hiện không dùng làm cổng
  được; bề mặt GIF trong menu cũng chưa được chụp kiểm chứng. Hai module trial
  giữ dormant mặc định cho tới khi có cổng hình ảnh/bundle đúng nghĩa. `[obs]`

Chưa đo ở các lát này: không `.meta`.
Ô không-meta **cố ý không** đo trên project thật: xoá `.meta` làm orphan `fileId`
theo cache (khớp theo path sẽ gán id mới + warn duplicate guid), mất luôn
`manifest` FBX đã persist trong meta, và các handler không còn đường cache-hit
nào — assets sẽ lỗi/không chạy cho tới khi convert lại từ đầu. Nếu cần đo ô này,
phải dùng một project copy tí hon chuyên dụng.

## 15. Việc còn mở (probe tiếp theo)

1. Observer `_patchmods` read-only đo theo từng file: handler/loại, prepare hit-miss,
   số lần `Meta.Save`, thời gian spawn từng converter, số `UpdateResourceByData` vào EditorApp.
   Warm + không-Temp (DigAPet, Steal-An-Egg) và DigAPet không-Cache đã đo ở mục 14;
   còn không-`Cache/` của Steal-An-Egg (dài, chỉ chạy khi cần) và không-`.meta`
   (chỉ trên project copy tí hon chuyên dụng — mục 14).
2. Đếm spawn thật của `ImportFBX.exe`/`Mesh2ColliderMesh.exe`/`PVRTexToolCLI*.exe` một lần cold-open
   (đã có số đếm DigAPet không-Cache ở mục 14).
   Black-box `ImportFBX.exe` — ĐÃ LÀM (2026-12-31, file copy trong thư mục tạm):
   usage đúng một file `<FBX> <output_dir> [parameters]`; stock gọi
   `[fbx, outDir, "globalscale=..;meshlimitation=..[;enabletangent]"]`;
   truyền 2 file FBX → in usage, exit −1, không output. Sàn mỗi spawn ~170 ms
   kể cả file 4–15 KB (khởi động tiến trình + SDK), nên batching trong một
   tiến trình không có sẵn — đòn bẩy còn lại là độ song song của pool `ve()`
   hoặc tự bọc một wrapper binary riêng (bề mặt lớn hơn, ngoài `_patchmods`). `[obs]`
3. Tách thời gian GameApp: window-open → Unity progress 1 → fetch `FEUserLevelData` →
   tải `.pck` → scene ready → GS join-ready. Đã đo: boot tới request dữ liệu đầu
   ~9,0–9,6 s; batch package đầu tiên gồm 9 Atlas `.pck` (rất nhanh, <55 ms/gói)
   và 16 gói `/packages/` (3 gói lớn ~2,1–2,7 s) (mục 14).
   Còn mở: mốc scene-ready chính xác trong wasm và nguyên nhân phiên kẹt sau tải
   ở Run 1 (heartbeat 1 tin/5 s, không có match traffic).
4. Thứ tự `LoadAtlasesFromCache` so với GIF/texture import — ĐÃ CHỐT (2026-12-31,
   đọc stock): `LoadAtlasesFromCache` chạy ở **đầu `Export`** (đường Build, chunk
   1370), không phải lúc open — nó nạp `Cache/Atlas/*/atlas.json` của lần build
   trước, đánh dirty khi md5 `merged_image.png` lệch `textureFileInfo`, và loại
   sprite nào có `md5Info` khác `gfile.__infoMd5` trong bộ nhớ. Import GIF/texture
   xảy ra trước đó ở llf lúc mở và gán `__infoMd5` trong bộ nhớ (bị serializer bỏ
   khi ghi `.meta` vì key `__*`), nên tính hợp lệ của build-atlas dựa vào import
   cùng phiên — GIF convert lại mỗi lần mở vừa tốn thời gian import vừa làm
   `merged_image` của atlas preview đổi, ép dirty ở build kế tiếp. `[code]`
5. Audit sâu từng module `_patchmods` — ĐÃ LÀM (2026-12-31, đọc toàn bộ module + đối
   chiếu stock `1.20.4830487` + đo thật trên DigAPet qua MCP):
   - `compile-dedupe`: **retired khỏi manifest** (file giữ dormant, pin manifest bump
     lên `1.20.4830487`). Bằng chứng: phiên đo với hit-logging cho 7 spawn /
     0 memo-hit / 0 coalesce (mở + 2 Run), key `88f64508` spawn lại đúng 3 lần.
     Cơ chế: `CallCompiler` chỉ có một call site từ `CompileInternal`, mà hàm này
     xoá `compiledOutputPath`/`editorGenPath` rồi chạy `GenerateEditorLib`
     (wrapper clear memo) trước khi spawn — memo không thể tới được; các gate stock
     (`isCompiling`/`buildScopeCount`/`compilingPromise`) đã tự serialize compile.
     Env purpose/trace/digest chỉ là telemetry recording-only (xác nhận ở
     `compiler/internal/studiowrap/telemetry.go`), routing dùng `FCC_BUILD_KIND`
     của publish-route. Nghiệm thu không dedupe: mở mới LoadProject 9,14 s, Run
     ready ~20 s, compile span 1,55 s như thường, không dòng spawn dedupe nào từ
     cửa sổ DigAPet mới (dòng bypass 06:16:20Z là từ cửa sổ PlantsVsZombies đang
     mở — renderer cũ giữ bản trong RAM tới lần reopen sau). Log `memo-hit`/
     `coalesce` giữ nguyên trong file dormant để đo lại nếu re-enable. `[obs]`
   - `cache-uptodate`: **giữ active, đã vá cứng** — snapshot `files` rỗng không còn
     qua được vacuous-hit, mọi output phải tồn tại với size > 0, và `snap.path`
     (khi có) phải khớp source hiện tại; kèm 7 test mới. Mọi nghi ngờ vẫn rơi về
     stock verbatim. Lát A/B (mục 14): tắt module này thì stock tự purge +
     reconvert 17 file audio mỗi lần mở warm (+~8 s ở `ve()`); giữ active. `[obs]`
   - `warn-off`: giữ (lọc đúng một chuỗi warn exact-match, không đổi hành vi khác).
   - `log-method-filters`: giữ — `HandleLogMsg` stock ở cả common~E lẫn gameview
     chỉ là switch `userLog*` thuần, field `seenMissingScriptLogs` được khai báo
     mà không dùng nên stock chưa tự khử missing-script spam.
   - `read-probe` / `import-observer`: probe sentinel-gated, giữ dormant mặc định.
   - `freeze-guard` / `startup-cache`: dormant như cũ (bằng chứng 0-hit từ trước).
     Lát tách ảnh hưởng `cache-uptodate` đã đóng bằng toggle một-module ở
     manifest deploy (mục 14), thay cho `DISABLE` toàn bộ.
6. Vai trò `fccompile_external.exe` trên bản cài hiện tại so với `fccompile.exe` trong slot.
   (Đã xác nhận qua observer: đường load-compile dùng `fccompile_external.exe`, 3,72 s.)
7. Đo lại đoạn tiền-`tx:build` của Build local (SaveProject đồng bộ?) khi máy rảnh:
   lượt Build 2 bị renderer block ~85 s trước tx nhưng nguyên nhân chưa chốt (mục 14).
8. Tách ba khoảng không-span trong `tx:publishCenter` (~44,5 s, mục 14) và nguyên
   nhân `visit` 45,25 s không spawn PVR ở Prebuild; Publish center thật và
   Prebuild `package.zip` đã đo ở mục 14.
9. Săn điểm tối ưu hoá luồng theo số đo trên (đào sâu app.asar JS trước, wasm sau):
   a. Open/import: llf chạy tuần tự qua một mutex với chi phí cố định theo file
   (stat + `Meta.Create` + fingerprint serialize meta) — ứng viên song song hoá
   phần stateless (stat/fingerprint/prepare-hit) trong khi giữ đường
   construction stock; GIF convert lại mỗi lần mở (không `onPrepareImport`,
   `__infoMd5` không persist vì serializer bỏ key `__*`). Đã thử dạng đúng của
   ý này (`gif-prepare-trial`, mục 14): ép cổng prepare trong `onImport` khi
   `source.gif` tươi — hit 19/19 trên Steal-An-Egg. Rủi ro còn lại: nhánh prepare
   không tự đóng atlas mới và `info` của nó thiếu `spriteNames`/`SpriteID` khi
   không có gfile cũ, nên bắt buộc qua cổng hình ảnh/bundle ở mục 13 trước
   khi giữ. Đo thật mục 14: trial ON còn kéo `atlas` từ 68,2 s xuống 4,5 s vì
   frame không bị viết lại nên không còn atlas dirty theo GIF; cổng còn mở là
   bề mặt menu dùng GIF và thực tế bundle stock vốn không byte-deterministic
   giữa các lần build; FAB đọc toàn bộ zip
   trước cả cache-check.
   b. Build/Publish: release luôn full-collect `-c` 37–59 s (đường incremental
   chỉ có ở tầng compiler của mình khi slot được dùng); prebuild `visit`
   45,25 s không spawn (đào `visitResources`/`strategy` trong common~ chunk);
   publishCenter còn ~44,5 s không-span + JSZip DEFLATE level 9 (22 s).
   c. Run/GameApp: kẹt 0% nằm ở đoạn join sau khi tải xong (mục 14) — đào mốc
   join-ready trong wasm GameApp (symbols/strings trong `.data`) đối chiếu
   log GS/client của debug session; phần này nằm ngoài tầm JS editor thuần.
10. Audit static spec trên stock đang cài — ĐÃ LÀM (2026-12-31):
    `diagnose` của asar-v2 chạy trên `app.real.asar` 1.20.4830487 thật cho
    **108 MATCH / 0 MISS** (baseline `8080e9cb…`), tức toàn bộ selection hiện
    tại còn áp được nguyên văn lên stock mới. Lưu ý phạm vi: diagnose chỉ
    chứng minh anchor còn khớp, không chứng minh ứng viên build đạt cổng
    bundle/gameview; và hai project đo trong mục 14 là DigAPet và
    **Steal-An-Egg** (bản clone), không phải StealAPet gốc — các module trial
    không có tên project trong logic (chỉ có trong comment). `[obs]`
11. Ứng viên cải tiến còn lại, xếp theo lợi ích/độ rủi ro sau các số đo trên:
    a. Promote `gif-prepare-trial` sau cổng hình ảnh menu dùng GIF (lợi ích đã
    đo: open −~10–25 s, atlas −64 s mỗi build trên Steal-An-Egg).
    b. Song song hoá `packageAtlas` theo atlas (giới hạn 4, giữ nguyên thứ tự
    push): chỉ còn giá trị cold/GIF-off vì GIF trial đã đưa atlas warm về
    4,5 s.
    c. Song song hoá `pacPcklet` ở tầng ensure platform-variant: chỉ lợi cho
    cold build (one-time), warm `visit` 17 s gần như toàn bộ là công việc
    JS tuần tự trong `visitResources` — song song hoá vòng lặp đó đụng
    shared collector nên rủi ro cao nhất trong nhóm này.
    d. llf stateless-parallel (stat/fingerprint/prepare): chi phí mở còn lại
    lớn nhất (loop 11–28 s tùy lượt), cần thiết kế riêng theo nguyên tắc
    mục 13.
12. Audit toàn tập plugin/patch đang có (2026-12-31): bề mặt đang deploy gồm
    24 static spec production trong app.asar ứng viên (`loader`,
    `loader-protocol-hook`, `publish-route`, `editorgen-stable-ids`, nhóm
    `ui-*` gồm save-compile-guard/saveproject-chunking/build-phase-yields/
    busy-guard...) cộng runtime `_patchmods`. Chồng lấn đã rà soát:
    - `import-observer` bọc `_importSingle`/`CheckCacheUpToDate` chồng với
      capture của `gif-prepare-trial` và fast-path của `cache-uptodate` —
      mọi wrap đều qua `_proto-scan.wrapOnce` với brand riêng nên xếp lớp
      an toàn theo thứ tự manifest; observer chỉ đo, không đổi thứ tự gọi.
    - `read-probe` (sentinel) bọc `fs.readFileSync`/`existsSync` toàn cục:
      nếu bật đồng thời với observer sẽ làm sai số đo — kỷ luật vận hành là
      không bật read-probe trong các phiên đo.
    - `warn-off` (console) và `log-method-filters` (HandleLogMsg) lọc hai
      lớp khác nhau, không chồng; phần static của `log-noise` vẫn ở trạng
      thái trial và không được chọn nên không double-filter.
    - `compile-dedupe` đã retire; `ui-autosave-no-compile` (trial, chưa
      chọn) xử lý cùng gốc rễ spawn thừa lúc save theo hướng cắt tại nguồn —
      nếu promote spec này thì dedupe càng không cần quay lại.
    - `freeze-guard`/`startup-cache` dormant: nếu bật lại, freeze-guard
      bọc `fs.*` mutator còn read-probe giữ brand của nó khi bọc tiếp;
      startup-cache đi qua `loader-protocol-hook` nên không tự đăng ký
      trùng protocol.
    - Perf/cache wiring còn mở: `pvr-parallel` (trial, semaphore PVR —
      phần atlas đã được `tt()` song song theo platform ở upstream, giá trị
      còn lại nằm ở `pacTexture` ensure), `mesh2collider-parallel` (trial,
      shape gameview đã khác ở stock mới), `atlas-parallel` và
      `gif-png-material` nằm trong denyList và không có file spec. `io-*`
      heap đã retire ở mục 12 giữ nguyên.
      Test trial trên DigAPet (cùng ngày): bật `gif-prepare-trial` +
      `combine-timeout-trial` + observer — GIF hit 2/2, gif inner 155 ms
      (OFF 570 ms), `Meta.Save` 0; Run ready và gameview render bình thường
      (combine không cần fallback vì `exportMainScene` chỉ 127 ms). Tổng
      `LoadProject` lượt này chậm (40,4 s) do nhiễu tải máy từ cửa sổ
      PlantsVsZombies đang mở cùng lúc, không quy cho trial. Hai trial nay có
      công tắc promote bằng manifest (`options.enabled: true` thay cho
      sentinel); mặc định trong repo vẫn dormant. `[obs]`
13. Audit perf/cache theo triệu chứng lịch sử (sprite vuông / mesh lỗi /
    texture trắng): gốc rễ chung của mọi vụ là **verdict được bỏ qua hoặc
    persist theo fingerprint yếu (meta+size+mtime)**. `io-prepare-persist`
    (retired 2026-12-31) gây mesh glitch liên tục, chỉ hết khi xoá
    `Temp/ProjectCache` chứa `prepared-memo.json` — verdict cũ được phục vụ
    vô hạn trong khi cache thật đã đổi. Cùng họ rủi ro: `atlas-skip` và
    `texture-pack-stat-skip` (ứng viên P2 chưa port), Tier3 package
    fingerprint (P3), `ui-compile-signature-skip` và cache-server family
    (denyList ADR-004, không còn file). `cache-uptodate` đang active cùng
    họ yếu-key này nhưng kiểm lại mỗi hit (mtime/ctime của source, path
    snapshot khớp, mọi output tồn tại với size > 0) nên rủi ro còn lại chỉ
    là đổi nội dung mà giữ nguyên size+mtime+ctime (công cụ sync giữ
    timestamp) — đánh đổi đã đo (tiết kiệm ~8 s `ve()` và toàn bộ audio
    reconvert mỗi lần mở) và ghi trong đầu module; không mở rộng thêm skip
    nào theo mẫu này. Ngược lại, `gif-prepare-trial` là dạng an toàn của
    atlas-skip: không bypass invalidation của stock, chỉ ngừng nguyên nhân
    gây false-dirty (viết lại frame mỗi lần mở). Bản trial nay còn tự điền
    `spriteNames`/`SpriteID` từ `atlas.json` trên đĩa khi nhánh prepare
    không tự đóng atlas (vá đúng điểm có thể gây sprite sai) — kèm test,
    suite 89/89. Nhóm song song hoá thuần (`bus-else-parallel`,
    `mesh-parallel`, `pvr-parallel` phần chunk:1370, `mesh2collider-parallel`
    phía gameview) không bỏ qua verdict nào nên rủi ro thấp hơn, nhưng vẫn
    cần cổng equivalence theo inventory từng file `.pck` (bundle nguyên vẹn
    không byte-deterministic kể cả stock-vs-stock) trước khi chọn vào
    selection; `freeze-guard`/`startup-cache` đo 0–0,5% hit nên dormant vô
    thời hạn khi chưa có bằng chứng mới. Bước tiếp đề xuất theo thứ tự:
    (1) cổng hình ảnh cho bề mặt menu dùng GIF rồi mới promote
    `gif-prepare-trial` bằng `enabled: true` trong manifest — ĐÃ LÀM
    (2026-12-31): Steal-An-Egg hit+backfill 19/19, bảng Leaderboard (nơi
    dùng sprite GIF) mở và render bình thường trong gameview, ảảnh
    `ui-snapshot` trong editor đen do camera NGUI không được chụp nên không
    dùng làm bằng chứng; DigAPet hit+backfill 2/2 và Run render bình
    thường. `gif-prepare-trial` đã promote bằng `enabled: true` trong
    manifest (không cần sentinel), kiểm chứng bằng lượt mở DigAPet sau khi
    gỡ sentinel: module tự cài và hit/backfill bình thường. (2) giữ
    `combine-timeout-trial` dormant tới khi hang tái hiện ở project khác;
    (3) equivalence harness cho một P1 parallel spec mỗi lần trên bản clone
    DigAPet không-Cache; (4) thiết kế riêng cho llf loop (stateless
    precompute) như một bước mới; (5) dựng lại ứng viên app.asar từ stock
    4830487 bằng selection hiện tại ở thư mục tạm và verify invariants để
    chứng minh bản đang deploy tái lập được từ catalog. `[code]` `[obs]`

## 16. Phase kế tiếp cho luồng editor (thứ tự thực hiện)

Nguyên tắc xuyên suốt: một thay đổi mỗi lần, bật bằng manifest option hoặc
selection, rollback là gỡ option/spec đó; mọi cổng đều là số đo thật (đếm
GFile, inventory từng file, gameview) theo mục 13.4 — không bật theo cảm tính.

- E1 (đã xong): promote `gif-prepare-trial` (`enabled: true`). Đang chạy mặc
  định trên mọi project mở cửa sổ mới; GIF hit/backfill là tín hiệu lành
  trong `fc-gif-prepare.jsonl`.
- E2' — Điều tra autosave khi alt-tab (đưa lên trước vì là lỗi hằng ngày):
  observer đã đo `SaveProject` theo reason; lượt đo có người thật alt-tab
  ra/vào giữa build sẽ xác định autosave có chồng lên build không. Ứng viên
  sửa đầu tiên là trial hoãn lượt `autoSave` khi đang build/đang save.
  `no-throttle` đã bị xoá (bật thử không tác dụng) và chunking đã gỡ khỏi
  catalog — hiệu lực thật của việc gỡ chunking chờ E3'.
- E3' — Candidate rebuild proof (đưa lên trước khi wire): build ứng viên
  app.asar từ `app.real.asar` 4830487 bằng selection hiện tại (diagnose đã
  MATCH 108/108) ra thư mục tạm, chạy verify invariants và inventory diff
  với bản đang deploy; nếu lệch thì dừng mọi wiring cho tới khi rõ nguyên
  nhân. Đổi candidate này cũng làm việc gỡ chunking có hiệu lực thật.
- E4' — Equivalence harness dùng chung: script chụp inventory đã sắp xếp
  (hash từng file trong `Cache/packages`, `Cache/Atlas/*/*.pck`,
  `Cache/Gif`) + đếm GFile/agg từ observer, chạy stock-vs-patched trên một
  bản clone DigAPet không-Cache. Đây là nền cho mọi wiring phía dưới.
- E5' — Wire từng P1 parallel spec một: `bus-else-parallel`,
  `mesh-parallel` (cùng leaf 6907, làm riêng), `pvr-parallel` (chỉ chunk:1370;
  phần 2650 upstream đã song song bằng `tt()`), `mesh2collider-parallel`
  (cần thêm kiểm tra collider trong gameview). Anchor của cả năm trial spec
  gồm `ui-autosave-no-compile` đã được kiểm tra trên stock 1.20.4830487 bằng
  build dry-run: `problems: 0` cả năm (2026-12-31) — rào cản còn lại là
  equivalence, không phải anchor.
- E6' — llf loop: thiết kế module trial mới chỉ song song hoá phần stateless
  (stat/fingerprint/prepare-hit) theo nguyên tắc mục 13, A/B warm và
  không-Temp trên DigAPet + Steal-An-Egg. Đây là chi phí mở còn lớn nhất.
- E7' — `combine-timeout-trial`: giữ dormant; promote chỉ khi hang tái hiện ở
  project thứ hai, kèm inventory diff của cây fallback. GameApp join: đào
  mốc join-ready trong wasm của GameApp (symbols/strings trong `.data`)
  đối chiếu log debug session để giải thích vụ kẹt sau tải của DigAPet
  Run#1. Chỉ nghiên cứu, không patch wasm.

## 17. E2 equivalence harness — kết quả lượt đầu trên DigAPet (2026-12-31)

Harness là `scripts/recon/inventory-snapshot.mjs`: chụp inventory đã sắp xếp
(sha256 + size từng file) của `Cache/packages`, `Cache/Atlas`, `Cache/Gif`,
`Cache/*.info` và bundle Debug. Trên DigAPet: đổi tên `Cache` thành
`Cache.bak-e2` (437 MB, còn nguyên tại chỗ), mở lạnh rebuild toàn bộ, Run
lạnh #1, Run ấm #2 cùng một cửa sổ:

- Mở lạnh: `LoadProject` 171,1 s (`ve()` 130,1 s). Run#1: `tx:build` 207,0 s
  (`visit` 151,2 s với PVR 491 + ETC2 482 spawn, `atlas` 41,5 s). Run#2 ấm:
  `tx:build` chỉ 17,2 s bên trong span transaction `build` đo được 324,9 s —
  transaction mở từ lần start đầu (~09:30:37Z) nhưng `_OnBuild` thực chất
  chạy 09:35:47–09:36:02Z; khoảng trống trùng thời điểm cửa sổ mất focus.
- Trước cold vs sau cold#1: cùng 448 file và dung lượng gần như y hệt
  (Atlas −65 byte, packages −2 byte trên tổng 165 MB), nhưng chỉ 97 file
  giữ nguyên hash: 274 file `.info` đổi hash cùng size, 3 file đổi size
  (gồm bundle), và 70 file thuộc 7 thư mục atlas mang id mới hoàn toàn —
  tức id atlas được cấp lại ngẫu nhiên khi rebuild lạnh, còn nội dung các
  `.pck` trong packages và toàn bộ `Cache/Gif` giữ nguyên hash.
- Cold#1 vs warm#2 (mức sàn nhiễu từng lần build): 434/448 file giống hệt;
  lệch chỉ gồm bundle, 9 file `Cache/Atlas/*.info` đổi hash cùng size và 2
  file package xuất hiện thêm ở lượt ấm. Đây là định nghĩa equivalence
  dùng được cho E3: so inventory theo từng file, loại `.info` và bundle
  khỏi tiêu chí pass, chuẩn hoá thư mục atlas theo tập hash nội dung thay
  vì tên thư mục.
- Giả thuyết unfocus-throttle: khoảng trống 310 s của transaction ở warm#2
  và các agg gap bất thường trước đây khớp với cơ chế Chromium throttle
  timer/rAF của cửa sổ không focus; spec trial `no-throttle` (thêm
  `backgroundThrottling:!1` vào webPreferences trong `background.js`,
  anchor còn khớp trên 4830487, chưa được chọn) là ứng viên trực tiếp cho
  hiện tượng "alt-tab ra là run/compile đứng, quay lại thì autosave dồn
  một loạt" — cần một lượt A/B có chủ đích (chạy build rồi alt-tab ra 60 s)
  trước khi wire. `[obs]`
- Cập nhật cùng ngày theo quyết định của chủ sở hữu: `no-throttle` đã từng
  bật thử và không có tác dụng đo được nên bị xoá (file spec ở cả v1/v2,
  entry allowlist v1, và đưa vào denyList); `ui-saveproject-chunking` cũng
  bị gỡ khỏi selection/active v1+v2, xoá file spec và đưa vào denyList —
  các yield `setTimeout(0)` mỗi 50 file của nó có thể bị kéo dài khi cửa sổ
  không focus, trong khi vòng lặp đồng bộ gốc của stock không phụ thuộc
  timer. Pin parity của ứng viên trên stock đóng băng cũ được tính lại
  tương ứng. Hiệu lực thực tế chỉ đến khi dựng lại candidate app.asar
  (bước E7) và deploy thay bản hiện tại; editor đang chạy vẫn chứa chunking
  cho tới lúc đó. Hướng nghi ngờ chính chuyển sang chuỗi autosave của
  stock: interval mặc định 10 phút gọi `SaveProject(autoSave)` vô điều kiện,
  mỗi lần đều bắn `BeforeSave` (compile-on-save) và duyệt toàn bộ gfile —
  cơ chế này có trước mọi patch của ta và observer nay đã có hook đo
  `SaveProject` theo reason để bắt bằng chứng khi alt-tab. `[code]`
