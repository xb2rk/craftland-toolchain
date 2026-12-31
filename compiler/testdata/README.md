# compiler/testdata

Fixture layout for the new compiler (branch refactor/v1). Every
feature row in `../FEATURE-MATRIX.json` names its planned fixture
path here; the archguard test enforces that a row may only be
marked `ported` once its fixture exists.

- `core/` — small hermetic behavior fixtures (one behavior family each).
- `edge/` — boundary cases around the same families.
- `false_positive/` — inputs that must NOT produce extra output
  (e.g. int literals mistaken for event/component dependencies).
- `corpus_v1/` — fixtures migrated from V1 `testdata` (snapshot `archived/` at tag `v1.0.0`)
  (paths cleaned of machine-absolute temp dirs during migration).
- `stock_oracle/` — expected outputs derived from stock compiler
  runs (seed: `lab/stock-oracle/expected`, canonicalized).
