# session-orchestration fixture

Covered by `compiler/internal/session/session_test.go`:
hermetic end-to-end compile (parse → registry → allocate →
check → lower → emit → assembly → manifest → validate →
materialize) over inline sources, asserting manifest import
edges (Scripts blob IDs) and ModuleDepend derivation from
resolved imports; fail-closed behaviour on invalid source;
operand-role inference from builtin EventID/PropID
signatures; ModeFull/GraphOnly/KeepName/Metadata transforms.

Real-project smoke (PlantsVsZombiesFCC, fish-it) is env-
gated in `realproject_test.go` (skips without
CRAFTLAND_PROJECTS_ROOT).
