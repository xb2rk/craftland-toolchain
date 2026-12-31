package studiowrap

// Shadow mode support: a bounded canonical parity sample written to
// shadow.jsonl for every shadow build. Stock allocates IDs independently on
// each run, so the sample compares stock and emitter outputs at the canonical
// name/owner level through the compiler's parity comparator, never by bytes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"craftland/compiler/backend"
)

const shadowDiffListLimit = 32

// shadowDiffSample is the bounded parity breakdown written to shadow.jsonl.
// Counts are complete; lists keep the first names/reasons only.
type shadowDiffSample struct {
	StockFiles          int      `json:"stockFiles"`
	EmitterFiles        int      `json:"emitterFiles"`
	MissingStockCount   int      `json:"missingStockCount,omitempty"`
	MissingStock        []string `json:"missingStock,omitempty"`
	MissingEmitterCount int      `json:"missingEmitterCount,omitempty"`
	MissingEmitter      []string `json:"missingEmitter,omitempty"`
	AssemblyDiffCount   int      `json:"assemblyDiffCount,omitempty"`
	AssemblyDiffs       []string `json:"assemblyDiffs,omitempty"`
	GraphDiffCount      int      `json:"graphDiffCount,omitempty"`
	GraphDiffs          []string `json:"graphDiffs,omitempty"`
	ManifestDiffCount   int      `json:"manifestDiffCount,omitempty"`
	ManifestDiffs       []string `json:"manifestDiffs,omitempty"`
	BindingDiffCount    int      `json:"bindingDiffCount,omitempty"`
	BindingDiffs        []string `json:"bindingDiffs,omitempty"`
}

type shadowEvent struct {
	Time              string            `json:"ts"`
	Mode              string            `json:"mode,omitempty"`
	Project           string            `json:"project,omitempty"`
	IdentityKey       string            `json:"identityKey,omitempty"`
	Status            string            `json:"status"`
	ExitCode          int               `json:"exitCode"`
	CacheHit          bool              `json:"cacheHit,omitempty"`
	SourceIndexReused bool              `json:"sourceIndexReused,omitempty"`
	Diff              *shadowDiffSample `json:"diff,omitempty"`
	Error             string            `json:"error,omitempty"`
	StockMS           int64             `json:"stockMs"`
	EmitterMS         int64             `json:"emitterMs,omitempty"`
	CompareMS         int64             `json:"compareMs,omitempty"`
	ElapsedMS         int64             `json:"elapsedMs,omitempty"`
}

func shadowStatus(rep backend.ParityReport) string {
	if rep.Equal() {
		return "equal"
	}
	return "diff"
}

func newShadowDiff(rep backend.ParityReport) *shadowDiffSample {
	return &shadowDiffSample{
		StockFiles:          rep.StockFiles,
		EmitterFiles:        rep.EmitterFiles,
		MissingStockCount:   len(rep.MissingStock),
		MissingStock:        limitShadowNames(rep.MissingStock),
		MissingEmitterCount: len(rep.MissingEmitter),
		MissingEmitter:      limitShadowNames(rep.MissingEmitter),
		AssemblyDiffCount:   len(rep.AssemblyDiffs),
		AssemblyDiffs:       limitShadowNames(rep.AssemblyDiffs),
		GraphDiffCount:      len(rep.GraphDiffs),
		GraphDiffs:          limitShadowNames(rep.GraphDiffs),
		ManifestDiffCount:   len(rep.ManifestDiffs),
		ManifestDiffs:       limitShadowNames(rep.ManifestDiffs),
		BindingDiffCount:    len(rep.BindingDiffs),
		BindingDiffs:        limitShadowNames(rep.BindingDiffs),
	}
}

func limitShadowNames(names []string) []string {
	if len(names) <= shadowDiffListLimit {
		return append([]string(nil), names...)
	}
	return append([]string(nil), names[:shadowDiffListLimit]...)
}

func appendShadowLog(path string, event shadowEvent) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func shadowLogPath(cfg Config, cwd, cacheRoot string) string {
	p := strings.TrimSpace(cfg.Getenv("FC_WRAPPER_SHADOW_LOG"))
	if p == "" {
		return filepath.Join(cacheRoot, "shadow.jsonl")
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, filepath.FromSlash(p))
}

func newShadowEvent(cfg Config, mode, rootAbs string, exit int) shadowEvent {
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	return shadowEvent{
		Time:     now().UTC().Format(time.RFC3339Nano),
		Mode:     mode,
		Project:  filepath.Base(filepath.Clean(rootAbs)),
		ExitCode: exit,
	}
}
