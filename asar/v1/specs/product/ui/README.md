# product/ui — UI/UX specs (Tier 2)

Editor/GameView chrome and interaction fixes. The rule for this group:
**UI specs must not touch compile/export/packaging anchors.** If a fix
needs a compile-path anchor, it does not belong here — it goes to
`product/compile/` under the Tier-1 publish-safety rules.

Most specs here are in the default active selection (they are the
always-on UI polish layer). They stay split one-concern-per-file so any
single behavior can be dropped from a candidate without touching the
others; grouping is documented here rather than by merging files.

## Clusters

- **Build chrome**: `ui-build-phase-yields`, `ui-build-run-busy-guard`,
  `ui-build-success-toast`, `ui-loading-cancel-wiring`,
  `ui-projectloading-minimize`.
- **Tabs & windows**: `ui-compact-tabbar`, `ui-compact-topbar`,
  `ui-tab-close-buttons`, `ui-tab-drag-wiring`,
  `ui-window-console-overview-toggle`, `ui-window-panel-toggles`,
  `ui-layout-reset-per-type`, `ui-layout-autosave-editor`,
  `ui-layout-autosave-gameview`, `ui-controls-no-expand-on-hover`,
  `ui-debug-menu`.
- **GameView**: `ui-gameview-panel-toggle`, `ui-gameview-toolbar-hide`.
- **Project/run lifecycle**: `ui-saveproject-chunking`,
  `ui-stoprun-grace`, `gv-localdb-harden` (trial).

## Tier-1-adjacent exceptions (documented, keep watching)

These live here for discoverability but touch the build/compile flow,
so compile-path rules apply to edits:

- `ui-fc-killswitch` — captures the spawned compiler child in
  CompileInternal and bridges CancelCompile into Build.CancelBuild.
  `publish-route` anchors on its output (`dependsOn`).
- `ui-loading-cancel-wiring` — wires cancel into Run/Build/AddClients
  loading progress; the kill itself stays stock CancelBuild +
  fc-killswitch.
- `ui-build-run-busy-guard` — blocks overlapping Build/Run.
- `ui-build-phase-yields` — yields between export phases so cancel is
  honored during long exports (Publish included; timing only).
