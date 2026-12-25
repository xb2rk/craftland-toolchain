# trials — experiments and probes

Two kinds of specs live here, with different lifecycles:

- **perf trials** (`perf/`): a hypothesis plus before/after measurement
  on a real project. Outcomes: promote to `product/` with the
  measurements linked from `evidence`, keep measuring, or retire with
  the measurements recorded in `retiredReason`.
- **probes** (`probes/`): measurement-only instrumentation (timing
  logs, counters). A probe exists to answer one question. Once the
  measurement is concluded and written up (audit/plan docs), the probe
  is retired — keeping probes around indefinitely only adds anchor
  rot when OB56 text shifts.

## Current state

Perf trials: `trial-atlas-sub`, `trial-export`, `trial-prefab`,
`trial-r16`, `trial-resource`, `trial-warm`. These feed the
`product/perf` families; none is default-active.

Probes: `trial-timing` (build-phase durations; re-anchored on
`publish-route`'s threaded `GenerateEditorLib(fcMode)` call — keep as
the standard build-timing tool), `ui-tab-profile`, `ui-yield`,
`ui-zz-wasm`, `visit-probe`, `zz-runtime-hud`, `gv-load-probe`.
Probes are opt-in and never part of a production candidate; retire
each one as its measurement concludes.
