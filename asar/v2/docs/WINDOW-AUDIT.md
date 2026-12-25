# Window Audit (2026-12-25)

Per-window review of Craftland Studio editor dialogs/panels against frozen
stock `1.20.4825069` (evidence from the bundle text: component classes,
getters, render loops, search paths). Goal: find lag, wrong-result, and
UX/QOL gaps fixable with app.asar patches. Priorities:

- **P1** — visible lag or wrong behavior on common paths.
- **P2** — moderate cost, grows with project size.
- **P3** — polish/QOL, small data.

Shared pattern found repeatedly: list getters re-filter/re-sort/rebuild on
every access, search inputs commit immediately per keystroke, and
`InfiniteList` is pagination (probe + grow), not virtualisation — DOM size
grows without bound while scrolling.

## ResourceRegisteration (registration dialog)

Status: **patched this round** (`ui-asset-search-perf` trial): debounced
applied search term, lowercase-name cache, 80-row render window (reset on search change) growing on
scroll, item-identity handlers (stock bug: filtered index used on the
unfiltered array), drag reorder. Follow-ups: the aside tree itself is
unwindowed (category count is small, acceptable); `checkAllScriptName`
only validates mounted inputs, so duplicate-name validation beyond the
rendered window relies on save-time checks in the helper.

## ModificationManager (module manager)

- `updateSearchList()` filters `allModInfo` on every search change, calling
  `$t(e.NameKey)` per module, then sorts by `order`. No debounce found.
- Module count is capacity-bounded (builtin + installed UGCModules), so
  lag is minor today.
- Verdict: **P3**. Optional: debounce 150ms + cache translated names.
  QOL already present: active mod persisted on hide, deep-link
  `OpenModPanel` from other windows.

## ComponentManagement

- Four getters (`officalComponents`, `customComponents`, `otherComponents`,
  `fccComponents`) each filter the full `componentList` (with per-item
  `isFccComponent` checks) on every access; `handleSearchComponent` applies
  the keyword immediately. Lists render through a child list component
  with `scrollToItem` support.
- Official component set is hundreds of entries and grows with modules.
- Verdict: **P2**. Fix shape: single-pass partition cached by list/search
  version, lowercase search cache, 150ms debounce. Same pattern as the
  registration dialog fix.

## EnumDialog

- `menuData` getter rebuilds all groups on every access; `getFccEnums()`
  re-iterates the FCC registrar map and rebuilds every enum's item array
  per access. Guarded only by `fccEnumsRefreshKey` reads.
- Search: shared `searchFn` does case-**sensitive** `includes` on
  key/label (`"vector"` will not match `Vector3`), applied per keystroke
  via `DialogMenu.handleSearch` (immediate).
- Verdict: **P2**. Fix shape: cache `menuData` by refresh key + enum
  module version; lowercase both sides in `searchFn`; debounce inside the
  shared `DialogMenu.handleSearch` (benefits Tuple/Alias/Event too).

## TupleDialog / AliasDialog

- `DialogMenu`-based trees; small project-defined data. Same
  case-sensitive immediate search as EnumDialog.
- Verdict: **P3** individually; covered by the shared DialogMenu fix above.

## eventDialog

- Uses the same `DialogMenu` with its own `searchFn` (same case-sensitive
  filter pattern) and `filteredMenuDataTop`/`filteredMenuData` getters in
  the shared component. Event catalog can be large (all modules).
- Verdict: **P2** via the shared DialogMenu fix; no dialog-local work.

## OverViewer (project overview file lists)

- `searchResult` getter: `filter` with `e.name.toLowerCase()` **and**
  `this.searchText.toLowerCase()` recomputed per item per access.
- `updateNewestFileTree()` rebuilds `fileList` on every
  `OnEvtProjectGFileChanged` of the matching type — during import/save
  bursts this rebuilds repeatedly.
- Verdict: **P2**. Fix shape: hoist the lowercased keyword, cache
  per-item lowercase names, throttle/coalesce tree rebuilds (trailing
  100–200ms), debounce the search text setter.

## GlobalSearch

- `SearchAll` awaits AI search first, then synchronously `LoadGFile`s
  every scene/UI/ECA file for Tag/Hierarchy/SceneObject/Blockly/Script
  categories. On large projects this is a long main-thread block per query.
- Results render fully per tab (counts display capped at 99+).
- Verdict: **P2** (P1 on very large projects). Fix shape: yield to the
  event loop every N files (chunked search with progress), cap per-tab
  rendered results with "show more", keep AI-first ordering. Search is
  enter/button-triggered, so no per-keystroke cost.

## CompPreview (compile preview)

- Table of compile output (`columns`/`data` loops), several search inputs
  in the dialog area. Data size = diagnostics of one compile; lag risk low.
- Verdict: **P3**. QOL worth having: copy-all-errors button if absent,
  case-insensitive filtering. Needs a closer look before patching.

## LayoutManageDialog

- Small preset list, no search. Verdict: **P3 / no action**.

## ResourcePackageViewer

- Lists dirty files (`drityGFiles`) for packaging; small data.
  Verdict: **P3 / no action**.

## Hierarchy

- Already virtualised: `showNodes` slices a window (`startIndex`..
  `endIndex`) over a flattened `visibleNodes` with a spacer-derived
  `contentHeight`. Search exists; flattening on expand/collapse is the
  remaining cost. Verdict: **healthy, no action**.

## Inspector / ObjectSelect search

- Debounced by `SearchInternal` (AI-chart speed limit, default 300ms);
  `HandleSearch` builds the result tree; below a result threshold it
  falls back to AI search. `isSearching` state exists.
- Verdict: **healthy**. QOL note: AI fallback on very short result sets
  can surprise (network-backed answers mixed with local ones); consider
  leaving as-is.

## AssetsFilesViewer (assets panel)

Status: **patched this round** (`ui-asset-search-perf`): debounced keyword
commits, index-pointer BFS + lowercase name cache, memoized `sortedData`,
table view paginated. Remaining: true virtualisation for folders with
thousands of files (window grows on scroll today), and a persisted manual
sort mode if reorder-in-panel is ever wanted (order is currently derived
from sort settings, so drag-reorder there has nothing to persist to).

## LogViewer

Status: **patched this round** (`ui-log-panel-perf`): filtered-result
cache, translation cache, 50ms publish coalescing, jump-to-end on
filter/next-page instead of staircase paging. Remaining follow-ups if
still laggy: tail-anchored rendering (latest window first) and true
virtualisation. See `SPEC-AUDIT.md`.

## ShopManager

- Drag between shelves/items already exists; data sizes small.
  Verdict: **P3 / no action**.

## Suggested order

1. Shared `DialogMenu` debounce + case-insensitive `searchFn` (one patch
   point, benefits Enum/Tuple/Alias/Event dialogs). **P2, cheap.**
2. ComponentManagement single-pass cached partition + debounce. **P2.**
3. OverViewer search hoist/cache + rebuild coalescing. **P2.**
4. GlobalSearch chunked yields + per-tab result cap. **P2/P1 on huge
   projects, higher risk — do last with a large-project test.**
