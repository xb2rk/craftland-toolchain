# Editor audit — editorview + gameview (2026-12-22)

Baseline: live build B-fixed+guard (5d35c9b6). Stock references are to
stock 50f8678c leaves. Applied Phase-1 specs are not re-litigated here;
this doc maps subsystems and lists improvement candidates with evidence.

## Subsystem map

### editorview (+ common~ED/E, common~)

- Shell/layout/docking: TopBar owns beforeWindowClose layout persistence
  (stock saves mainly on close). Ours: editor layout autosave spec.
  Tab drag-to-dock wired, close buttons added, expand-on-hover disabled
  only for Controls/ObjectSelect (other panels keep stock float).
- Loading: ProjectLoading weighted steps (Show(title, steps[{eventName,
  weight}], opts) -> onShow/onProgress; displayProgress = ceil(100*p),
  no smoothing, detail only when a step supplies filename/message.
  Ours: minimize pill (fixed corner chip), cancel wiring on Run/Build/
  AddClients, kill-switch bridge to fccompile child.
- Save: SaveProject fires OnEvtProjectBeforeSave, awaits wait-promises
  (scene SaveScene lives there, synchronous serialize+gzip), then writes
  dirty gfiles (ours: writes in chunks of 50 with yields).
  Auto-compile on save: ours now guards by dirty-file extensions
  (ui-save-compile-guard, production).
- Compile: CompileInternal deletes compiled+EditorGen dirs, regenerates
  EditorGen, spawns fccompile. Ours: signature-skip before deletion
  (still misses sometimes — W4), runtime scheduler serializes spawns
  (memoize rarely hits because outputs are deleted first), cancel via
  CancelCompile/__fcChild.
- Build/Export (measured 2026-12-22): build 38.9s of which exportFCG
  (compile) 29.8s and a second ~30s fccompile at open; resourceExport
  6.1s (atlas 3.7s, visit 1.6s, strategy 0.39s). Ours: phase yields,
  busy guards, tier3 async packaging.
- Resources: 6907 loadData feeds editor preview (meshes/materials/PVR)
  — parallelized and ordered ours.
- Console/log: HandleLogMsg variants (93161 switch stores + editorview
  logType-4 toast). log-noise spec exists but is NOT in active set.
- Timers: 6 setInterval sites in editorview leaf (purposes not yet
  classified — follow-up).

### gameview

- Shell/layout: constructor hardcodes Unity 60 / Console+GamePerformance
  40 (stock); ours: per-client layout autosave, toolbar hide/restore,
  Console/Profiler toggle buttons.
- Unity host: mounted() Shows FE_0_F_RUNTIME_LOADING with UNITY_VUE_LOAD
  step (progressKey UnityWebGL). setupGameViewLoadFeedback relays store
  progress into the client: nd -> gameViewDebugBridge.setUnityProgress,
  gc(false) -> setJoining('Unity loaded, joining match'). The in-game
  loading percentage is therefore driven by editor-side store events;
  a missed gc(false) leaves the Unity loading overlay up while the game
  itself runs — matching the reported occasional 0% symptom.
- Bridge/UDP: secret-key IPC (ipc.init_udpclient_key), OnCreateUDP /
  OnCloseUDP / OnSendUDPMessage / OnU2VMessage; debug bridge forwards
  breakpoint idMap to debugView.
- Profiler: profilerSessionManager (start/stop recording, capturing
  state icon), dynamic_profiler command.
- LocalDB (class Qi): per-client JSON tables in Temp/UGCDatabase;
  saveLocalDB does direct WriteFileSync(JSON) (non-atomic) and
  loadToCache does JSON.parse without a guard — corrupt file => throw
  on the play path. Hardening candidate (atomic write + parse guard).
- Terminal input component + keyboard tool prompt (hover handlers).

## Improvement candidates (prioritized)

1. **0% load-feedback probe (trial)**: log gc/nd store events + bridge
   calls with timestamps to TEMP in a trial variant; capture next
   occurrence to distinguish missed-event (editor relay) vs Unity-side
   stall. Pair with no-throttle trial (hidden-window timer throttling
   is a plausible contributor; focus probe saw 62/183 hidden samples
   and one 2.57s timer gap in a normal run).
2. **LocalDB hardening spec**: atomic tmp+rename writes, JSON.parse
   guard, coalesce frequent saves. Self-contained, low risk.
3. **Enable dormant editor specs** after per-spec review: log-noise
   (FE spam), no-throttle (minimize freeze), project-create-refresh.
   One variant build + live check.
4. **Loading pill QoL**: current phase name + elapsed time (detail is
   often empty); optional progress smoothing is cosmetic — skip.
5. **Scene save async gzip** (B4): content-keyed stash + zlib async;
   needs canonical-output harness first.
6. **Compile dedupe open-vs-build** (~30s/Play): PARKED by user;
   needs argv-equivalence evidence from next measurement round
   (trial-timing spawn events now log argv).
7. **visitResources parallelization**: measured 1.6s — low value, defer.

Not audited yet: the 6 editorview + 2 gameview setInterval sites,
Hierarchy/Inspector search and virtualization, undo/redo costs,
terminal component behavior, debugView beyond layout autosave.

## 2. Deep-dive findings (2026-12-22, timers/config/console)

- setInterval sites classified: editorview logout checker (1s, date
  compare only), MCP recommend busy tick (250ms counter, gated),
  PreviewManager continuous/FBX refresh (bounded by duration
  timeouts), stock autosave (AutoSaveTime setting: 10m/30m/1h/never;
  shows success toast each save — QoL candidate: suppress toast for
  autoSave reason), AI-search rate limiter. Gameview: page-load poll
  (library), ECA wsCache eviction timer. No pathological polling found.
- Console is feature-complete in stock: evt.console.filterChange /
  clearLog / findUnreadLog / selectlog all exist. Improvement is
  source-side noise reduction (log-noise spec, dormant), not new UI.
- Hierarchy search exists in stock (showSearch + searchText input,
  duplicated component copies). Prefab ids are present in hierarchy
  data (prefabId) — override indicators unverified, needs UI check.
- Dev knobs worth knowing: FEMiscGlobal JSON (TotalMeshLimit,
  MeshLimit=5e4 default, MeshAutoOptimizationLimit,
  TotalMeshAutoOptimizationLimit) caps mesh work; launch-arg config
  keys skipoptimize/beta/project-* feed compile argv. surfacing mesh
  limits read-only in Debug is a possible QoL, low value.
- Unity-port candidates with evidence: (a) clear-console-on-play —
  clearLog event exists, auto-clear trigger unverified; (b) preview
  transport controls — PreviewManager already has play-single-frame /
  continuous internals, UI surface unverified; (c) error-pause — no
  evidence of bridge support, skip unless bridge audit finds a hook.
- Dormant production specs ready to enable after review: log-noise,
  no-throttle, project-create-refresh (all status production, none in
  active set). Recommended combined trial with gv-load-probe kept on.
