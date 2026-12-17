package generation

// Detail is the typed observability/control record threaded through
// the merge engine. It lives in generation (below merge and
// isocompile in the dependency graph) so both can share it without
// an import cycle. It replaces the former map[string]any "detail"
// bus, where control-flow decisions (stub semantic-skip, adaptive
// cost bucket, parallel-shard aggregation) were made by reading
// untyped entries back by string key.
//
// Two tiers:
//   - Typed fields for everything merge itself reads back or the
//     wrapper reads to make decisions (cost bucket, stub verdict
//     classification inputs, shard aggregation inputs). These are
//     compile-checked; a typo no longer silently compiles.
//   - Extra for wrapper-owned log-only keys (changed/added lists,
//     pre-gate annotations, replication proof stats, stub shadow
//     probe results) that merge never reads. They round-trip into
//     the shadow-log fields map unchanged via Fields().
//
// Fields() marshals to the exact key set the former map produced
// (same spellings), so shadow-log.jsonl and v1 observer records are
// byte-compatible.
type Detail struct {
	// Control-flow inputs (read back by TryEarlyServeAttempts and
	// the wrapper adaptive-cost recorder).
	CostBucket     string
	SkipReason     string
	StubAttempt    string // inner MergeFromIso verdict from a stub attempt
	StubUnmapped   string // stub attempt's unmappedSample, for the rtype retry rule
	StubServeErr   string
	StubSkipFull   bool
	StubRetryRtype bool

	// Diagnostics written by merge gates (log-only, but typed so the
	// writers stay checkable).
	PairMismatch      string
	Conflicts         string
	ConflictGraph     string
	ValidationError   string
	UnmappedSample    string
	BodyGroupMismatch string
	BodyGroupVerified bool

	// Interface-delta classification (M2/full-incremental telemetry;
	// must survive the stub failure path into the outer detail).
	InterfaceAppendOnly        bool
	InterfaceAddedMembers      int
	M2AppendGraphs             int
	DanglingRef                string
	FullIncrementalRefsChecked bool
	RenameExternalRefs         int

	// Merge outcome counters. Pairs!=nil marks that the merge
	// reached the success bookkeeping stage (the former code wrote
	// pairs/componentNameMapped/transformed unconditionally there).
	Pairs               map[string]any
	ComponentNameMapped int
	Transformed         int
	CallerRefsUpdated   int
	RegIDOld            string
	RegIDNew            string
	RegIDRemappedFiles  int

	// Isolated-compile telemetry.
	IsoSec            float64
	IsoCollection     string
	IsoErr            string
	IsoRetryTimeoutMs int64

	// Parallel-iso telemetry (frozen feature; see paralleliso.go).
	ParallelIsoFallback     string
	ParallelIsoScErr        string
	ParallelIsoScBad        string
	ParallelIsoManifestMiss string
	ParallelIsoShards       int
	ParallelIsoWorkers      int
	ShardWallMs             int64
	ShardCompilerSec        []float64
	ShardIndexMs            int64
	ShardMergeMs            int64
	ShardUnionMs            int64
	ShardOracleMs           int64
	ShardCleanupMs          int64
	ParallelIso             bool
	ParallelIsoSec          float64

	// Extra holds wrapper-owned log-only keys (pre-gates, stub probe,
	// replication proof, planner suppression). Merge never reads it.
	Extra map[string]any
}

// RegRemapIDs carries the registration-suffix remap computed by the
// merge engines to the symbol staging step, as typed data (not via
// the observability Detail). It lives here (below merge and
// isocompile) so both can share it without an import cycle.
type RegRemapIDs struct{ Old, New string }

// NewDetail returns an empty Detail ready for one merge attempt.
func NewDetail() *Detail { return &Detail{Extra: map[string]any{}} }

// Clone returns a copy whose Pairs/Extra maps are independent
// (shallow). Used where the former code copied the detail map
// before a nested merge attempt.
func (d *Detail) Clone() *Detail {
	if d == nil {
		return NewDetail()
	}
	out := *d
	if d.Pairs != nil {
		out.Pairs = make(map[string]any, len(d.Pairs))
		for k, v := range d.Pairs {
			out.Pairs[k] = v
		}
	}
	if d.Extra != nil {
		out.Extra = make(map[string]any, len(d.Extra))
		for k, v := range d.Extra {
			out.Extra[k] = v
		}
	}
	return &out
}

// Fields renders the detail as the shadow-log fields map, with the
// exact key spellings the former map[string]any produced.
func (d *Detail) Fields() map[string]any {
	if d == nil {
		return map[string]any{}
	}
	f := make(map[string]any, len(d.Extra)+24)
	for k, v := range d.Extra {
		f[k] = v
	}
	if d.CostBucket != "" {
		f["costBucket"] = d.CostBucket
	}
	if d.SkipReason != "" {
		f["skipReason"] = d.SkipReason
	}
	if d.StubAttempt != "" {
		f["stubAttemptVerdict"] = d.StubAttempt
	}
	if d.StubUnmapped != "" {
		f["stubUnmappedSample"] = d.StubUnmapped
	}
	if d.StubServeErr != "" {
		f["stubServeErr"] = d.StubServeErr
	}
	if d.StubSkipFull {
		f["stubSkipFullIso"] = true
	}
	if d.StubRetryRtype {
		f["stubRetryFullIsoForRtype"] = true
	}
	if d.PairMismatch != "" {
		f["pairMismatch"] = d.PairMismatch
	}
	if d.Conflicts != "" {
		f["conflicts"] = d.Conflicts
	}
	if d.ConflictGraph != "" {
		f["conflictGraph"] = d.ConflictGraph
	}
	if d.ValidationError != "" {
		f["validationError"] = d.ValidationError
	}
	if d.UnmappedSample != "" {
		f["unmappedSample"] = d.UnmappedSample
	}
	if d.BodyGroupMismatch != "" {
		f["bodyGroupMismatch"] = d.BodyGroupMismatch
	}
	if d.BodyGroupVerified {
		f["bodyGroupVerified"] = true
	}
	if d.InterfaceAppendOnly {
		f["interfaceAppendOnly"] = true
		f["interfaceAddedMembers"] = d.InterfaceAddedMembers
	}
	if d.M2AppendGraphs != 0 {
		f["m2AppendGraphs"] = d.M2AppendGraphs
	}
	if d.DanglingRef != "" {
		f["danglingRef"] = d.DanglingRef
	}
	if d.FullIncrementalRefsChecked {
		f["fullIncrementalRefsChecked"] = true
	}
	if d.RenameExternalRefs != 0 {
		f["renameExternalRefs"] = d.RenameExternalRefs
	}
	if d.Pairs != nil {
		f["pairs"] = d.Pairs
		f["componentNameMapped"] = d.ComponentNameMapped
		f["transformed"] = d.Transformed
	}
	if d.CallerRefsUpdated != 0 {
		f["callerRefsUpdated"] = d.CallerRefsUpdated
	}
	if d.RegIDOld != "" || d.RegIDNew != "" {
		f["regIDOld"] = d.RegIDOld
		f["regIDNew"] = d.RegIDNew
		f["regIDRemappedFiles"] = d.RegIDRemappedFiles
	}
	if d.IsoSec != 0 {
		f["isoSec"] = d.IsoSec
	}
	if d.IsoCollection != "" {
		f["isoCollection"] = d.IsoCollection
	}
	if d.IsoErr != "" {
		f["isoErr"] = d.IsoErr
	}
	if d.IsoRetryTimeoutMs != 0 {
		f["isoRetryTimeoutMs"] = d.IsoRetryTimeoutMs
	}
	if d.ParallelIsoFallback != "" {
		f["parallelIsoFallback"] = d.ParallelIsoFallback
	}
	if d.ParallelIsoScErr != "" {
		f["parallelIsoScErr"] = d.ParallelIsoScErr
	}
	if d.ParallelIsoScBad != "" {
		f["parallelIsoScBad"] = d.ParallelIsoScBad
	}
	if d.ParallelIsoManifestMiss != "" {
		f["parallelIsoManifestMiss"] = d.ParallelIsoManifestMiss
	}
	if d.ParallelIsoShards != 0 {
		f["parallelIsoShards"] = d.ParallelIsoShards
	}
	if d.ParallelIsoWorkers != 0 {
		f["parallelIsoWorkers"] = d.ParallelIsoWorkers
	}
	if d.ShardWallMs != 0 {
		f["shardWallMs"] = d.ShardWallMs
	}
	if len(d.ShardCompilerSec) != 0 {
		f["shardCompilerSec"] = d.ShardCompilerSec
	}
	if d.ShardIndexMs != 0 {
		f["shardIndexMs"] = d.ShardIndexMs
	}
	if d.ShardMergeMs != 0 {
		f["shardMergeMs"] = d.ShardMergeMs
	}
	if d.ShardUnionMs != 0 {
		f["shardUnionMs"] = d.ShardUnionMs
	}
	if d.ShardOracleMs != 0 {
		f["shardOracleMs"] = d.ShardOracleMs
	}
	if d.ParallelIso {
		f["parallelIso"] = true
		f["parallelIsoSec"] = d.ParallelIsoSec
	}
	if d.ShardCleanupMs != 0 {
		f["shardCleanupMs"] = d.ShardCleanupMs
	}
	return f
}

// SetExtra records a wrapper-owned log-only key.
func (d *Detail) SetExtra(key string, v any) {
	if d.Extra == nil {
		d.Extra = map[string]any{}
	}
	d.Extra[key] = v
}

// ExtraString reads a wrapper-owned string key ("" when absent).
func (d *Detail) ExtraString(key string) string {
	if d == nil || d.Extra == nil {
		return ""
	}
	s, _ := d.Extra[key].(string)
	return s
}
