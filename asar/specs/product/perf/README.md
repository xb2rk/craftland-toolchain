# product/perf — performance specs (Tier 0: never for Publish without the B3 gate)

These specs speed up editor build/load/export paths. **None of them is
in the default active selection**, and none may be enabled for
Publish/Build packaging until the Publish package runtime gate (Track B3
in `.agents/plan/PHASE-5-TRACK-B.md`: material/texture/animation/prefab/
scene validated on a real client) is green and an ADR records the
decision. Preview-only wins still need before/after measurement on real
projects; "editor looks fine" is not evidence — `atlas-parallel` was
retired precisely because it broke in-game sprites while the editor
preview stayed fine.

## Families

| Family          | Specs                                                                                                           | Notes                                                                                                                                                                               |
| --------------- | --------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Atlas           | `atlas-skip`, `texture-pack-stat-skip` (trial)                                                                  | Fingerprint v2 with per-source content hashes; stat-skip is a trial.                                                                                                                |
| Tier3 packaging | `atlas-tier3-await`, `atlas-tier3-dogzip`, `atlas-tier3-package-fp`, `atlas-tier3-prepare`, `atlas-tier3-sweep` | Split from the v1 monolithic `tier3-egd`. Async package saving + fingerprint cache; each needs its own publish gate leg. `atlas-tier3-prepare`/`-sweep` only touch cache retention. |
| Parallel export | `bus-else-parallel`, `mesh-parallel`, `mesh2collider-parallel`, `pvr-parallel`                                  | Bounded concurrency on stock-sequential paths. Package-affecting; treat like tier3. Precedent: `atlas-parallel` retired 2026-12-22 (in-game breakage).                              |
| Scene COW/gzip  | `scene-cow-p1`, `scene-gzip-stash-p2`                                                                           | Copy-on-write scene serialization + gzip stash on the OB56 callsites. Can affect published scene packages; B3 gate applies.                                                         |
| Import          | `sprite-import`                                                                                                 | Verifies sprite metadata/registration before Project CREATE. Editor-side only, but changes import outcomes.                                                                         |

## Rules

- Opt-in only, selected explicitly (`--only <id>`); never added to
  `active.json` without the B3 gate + ADR.
- Every spec in this group needs measurements (before/after, real
  project) linked from its `evidence` field before promotion.
- If a spec is measured and rejected, move it to `specs/retired/` with
  `retiredReason`/`retiredDate` (enforced by `validateSpecs`) instead of
  leaving it in limbo.
