# P6 Plan - IR + Lower (compiler-v2.5)

## Goal
- Ha AST + sema facts thanh IR typed, deterministic, pure (no IO), lam input cho P7 emit/assembly/validate.
- V1 behavior la baseline port theo hang muc; V2 chi lay seam/structure lesson (typed IR, boundary sach), khong copy 1:1.

## Inputs / Outputs
- Input: source.Snapshot facts (da co), toolchain.Generation, AST da parse, sema.Index + typed check facts (can export co chu dich).
- Output: ir.Program/Module typed (ten tam), de cho emit; diagnostics typed (contract.Diagnostic).
- Khong doc file, khong env, khong goroutine trong core ir/lower.

## Preconditions
- [x] P5 parser+sema corpus gate xanh (PVZ/fish-it/release scoped).
- [~] P5.0.6 unknown-arg (typeof/generic postfix) con deferred cho evidence (subagent dang vac GRAMMAR/ffugclanguage; neu can them REA/IDA fccompile).
- [ ] Chot sema handoff API: cai gi la semantic fact public (symbol IDs, resolved types, call targets, implicit conv markers) vs internal.

## Checklist
- [ ] P6.0 IR contract
  - Dinh nghia typed IR nodes/enums/IDs (khong map[string]any, khong stringly field lookup o emit boundary).
  - Tach ro: type refs, symbols, literals, exprs, stmts, decls, graph/module.
  - Deterministic ordering/IDs do contract quy dinh.
- [ ] P6.1 Sema handoff
  - Export typed facts can cho lower (resolved callee, resolved type, selected overload/target kind, entity/script receiver info).
  - Khong de lower di resolve lai bang string.
- [ ] P6.2 Lower expressions
  - Literals (int/float/string/bool/Color/Vector*/entity/nil), unary/binary/cast/typeof, member/index/call/generic-postfix.
  - Giu behavior V1 da pass o sema: numeric domains, strict assignability outcomes, collection constructors, entity singleton rules (DEBT thisEntity/globalEntity can validate).
- [ ] P6.3 Lower statements/decls
  - var/assign/compound/inc-dec/if/for/foreach/switch/match/return/block/exprstmt.
  - Func/async/out params/defaults; event handlers; graph vars/consts/imports.
- [ ] P6.4 Module/graph lowering
  - Project graph modules + header/lib tiers boundary ro rang.
  - Script alias / ScriptID / EventID/PropID operand roles theo sema facts (D-020).
- [ ] P6.5 Parity fixtures + oracle harness
  - Unit fixtures theo hang muc (expression, call, control flow, entity/script alias, collections).
  - Corpus-shaped fixtures trich tu PVZ/fish-it khi can (khong hardcode project behavior).
  - Stock/oracle comparison hook cho P7 (golden/REA evidence khi binary behavior chua ro).

## Acceptance
- go test ./compiler-v2.5/... -count=1 + go vet xanh.
- Lower deterministic, no panic tren fuzz/corpus parse inputs.
- Khong co stringly semantic keys trong IR/lower; typed IDs/handles only.
- Moi rule lowering co fixture + nguon (GRAMMAR/V1 evidence/probe).

## Risks / DEBT to carry
- P5.0.6 unknown-arg handling (typeof/generic postfix) chua co stock evidence.
- thisEntity/globalEntity typing da sua theo user evidence nhung can validate them (DEBT PLAN-P5).
- Mot so type compatibility hien con permissive o unknown/nominal cases; phai khoa bang fixture khi cham.
