# Traceability Matrix (v0)

- **Ngày:** 2026-12-17
- **Cập nhật:** khi hoàn thành phase hoặc thêm yêu cầu/test mới.
- Ký hiệu: `Unit` là nơi hiện thực chính; `Test/Gate` là bằng chứng bắt buộc; `Phase` là lúc phải xanh.

| ID     | Yêu cầu                                                               | Unit / package                           | Test / Gate                                                  | Phase     |
| ------ | --------------------------------------------------------------------- | ---------------------------------------- | ------------------------------------------------------------ | --------- |
| REQ-01 | Compiler tất định, không phụ thuộc map order                          | `compiler/internal/{index,alloc,emit}`   | T1 property determinism + golden; T2 canonical parity        | R1        |
| REQ-02 | Worker count không đổi output                                         | `compiler/internal/compiler` + semaphore | T1 1/2/4/8 worker byte-identical                             | R1        |
| REQ-03 | Symbolic IR trước ID; ID chỉ ở allocator                              | `compiler/internal/{bind,ir,alloc}`      | Unit + review boundary; fixture ID-free cache                | R1        |
| REQ-04 | Dialect descriptor data-driven; implicit enum không spawn stock       | `compiler/internal/dialect`              | Unit descriptor + fixture enum parity; test không exec stock | R1        |
| REQ-05 | Một wire codec duy nhất                                               | `compiler/internal/compwire`             | Roundtrip + fuzz + test cấm duplicate codec                  | R1        |
| REQ-06 | Validator độc lập bắt lỗi âm                                          | `compiler/internal/validate`             | T1 negative controls (owner/PropID/event/type/proof/archive) | R1        |
| REQ-07 | Parity canonical với stock 4 corpus                                   | `compiler` + `lab/` harness              | T2 `crafttool oracle` report                                 | R2/R3     |
| REQ-08 | Parity reject/diagnostic với stock                                    | `compiler` + `dialect/diagnosticMap`     | T2 reject fixtures (DigAPet + synthetic)                     | R1/R2     |
| REQ-09 | L1 parse cache theo file, chỉ dữ liệu trước ID                        | `compiler/internal/cache` + parser       | T1 key invalidation + "chỉ parse lại file đổi"; fuzz         | R2        |
| REQ-10 | L3 exact bundle cache key đầy đủ, chứa ID hợp lệ                      | `compiler/internal/{contract,cache}`     | T1 key matrix + tamper/stale/cross-gen; T2 HIT benchmark     | R2        |
| REQ-11 | Không serve chéo producer/backend                                     | `compiler/internal/cache`                | T1 namespace test; wrapper route test                        | R2        |
| REQ-12 | Cache không chứa `StringCollection`                                   | `compiler/internal/cache`                | T1 scanner reject + archive test                             | R2        |
| REQ-13 | Atomic stage/rename, lock project, prune an toàn                      | `compiler/internal/cache`, `wrapper`     | T1 crash/cancel/concurrent build tests; T3 2 Studio          | R2        |
| REQ-14 | Wrapper mỏng: route/lock/telemetry/fallback                           | `wrapper/`                               | T1 argv/env/route tests; T3 Studio smoke                     | R2/R3     |
| REQ-15 | Publish luôn stock direct tới khi package gate                        | `wrapper/` + route policy                | T1 policy test; T3 Publish stock; ADR nếu đổi                | R2–R5     |
| REQ-16 | Cutover shadow/pilot/Preview + rollback                               | `wrapper/` + release manifest            | T3 shadow diff, Run Game, rollback drill                     | R3        |
| REQ-17 | Monorepo tách unit Go/JS, CI path filter                              | toàn repo                                | `crafttool verify`; CI path filter; import boundary test     | R0/R4     |
| REQ-18 | Test thật 3 tầng, corpus ngoài Git                                    | `lab/` + `testdata/` + `tools`           | T1 CI; T2 bundle release; T3 checklist                       | R0–R5     |
| REQ-19 | REA/Ghidra oracle có evidence, không copy code                        | `memory/EVIDENCE.md`, `lab/`             | Evidence entry + fixture/test cho mỗi phát hiện              | mọi phase |
| REQ-20 | Tối ưu dựa trên đo, có before/after                                   | `tools`/`lab` bench                      | Benchmark + số liệu trong evidence/CHANGELOG                 | R2/R5     |
| REQ-21 | ASAR/loader/runtime là unit riêng, không rewrite trong track compiler | `asar/`                                  | Unit verify riêng + boundary CI; Track B gates               | R4/B0–B5  |
| REQ-22 | fc-format/lint v2 tách riêng, dùng grammar/CST khi ổn định            | `devtools/`                              | Track B5; corpus edge cases                                  | B5        |
| REQ-23 | Docs/plan cập nhật trước/sau mỗi phase                                | `.agents/` + `docs/` + `CHANGELOG.md`    | Review checklist + traceability update                       | mọi phase |
| REQ-24 | Không thêm Go dependency ngoài stdlib khi chưa có ADR                 | tất cả Go units                          | `go.mod` diff + `crafttool verify`                           | mọi phase |
