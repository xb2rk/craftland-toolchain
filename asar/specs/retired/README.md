# retired — turned-off specs, with reasons

A spec lands here when it is turned off for good (measured worse,
superseded, premise refuted) — not merely because it is opt-in
(opt-in production/trial specs stay in their domain folders). Staging
excludes this directory, so nothing here can enter a candidate
accidentally.

## Required fields (enforced by `validateSpecs`)

Every file here must carry:

- `title` — short name of what the patch did.
- `description` — what it did and why it seemed right.
- `retiredReason` — why it was turned off, with evidence (measurement,
  live breakage, superseding spec/module, ADR).
- `retiredDate` — `YYYY-MM-DD`.

Specs retired after live breakage or a refuted premise are also added
to `DENY_LIST` in `asar/src/specs/types.ts` so the builder refuses them
even if selected by hand.

## Canonical spec → runtime module replacements

When a static spec's job moved to a loader runtime module
(`asar/runtime/modules/`), the spec is retired and the module is the
canonical implementation — do not maintain both copies.

| Retired spec                         | Canonical implementation                                                                  |
| ------------------------------------ | ----------------------------------------------------------------------------------------- |
| `startup-cache`                      | runtime module `startup-cache` (bounded LRU, main context)                                |
| `cache-uptodate-fix`                 | runtime module `cache-uptodate`                                                           |
| `audio-skip`                         | runtime module `cache-uptodate` (caller-side duplicate removed)                           |
| `warn-off`                           | runtime module `warn-off`                                                                 |
| `log-noise` (HandleLogMsg part only) | runtime module `log-method-filters`; the spec itself remains opt-in for its other filters |

Cache-server family (`cache-server`, `cache-server-v2`, `cache-ram`,
`cache-headers`, `cache-diagnostic`, `server-tuning`) is permanently
excluded by ADR-004 and deny-listed.

## Reviving a retired spec

Move it back to its domain folder, delete the retired fields, and
attach new evidence (measurement or live proof) plus a Studio T3 pass.
Deny-listed specs additionally need the ADR amended first.
