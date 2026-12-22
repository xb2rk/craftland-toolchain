package emit

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Profile accumulates optional bundle-generation stage timings
// (FC_COMPILER_PROFILE). Nil receivers are no-ops, so callers thread a
// possibly-nil *Profile through indexing and bundle assembly.
type Profile struct {
	started time.Time
	stages  map[string]time.Duration
	Counts  map[string]int
}

// StartProfile returns a Profile when FC_COMPILER_PROFILE is set, or
// nil (all recording becomes a no-op).
func StartProfile() *Profile {
	if os.Getenv("FC_COMPILER_PROFILE") == "" {
		return nil
	}
	return &Profile{time.Now(), map[string]time.Duration{}, map[string]int{}}
}

// Start returns the stage start mark for Record.
func (p *Profile) Start() time.Time {
	if p == nil {
		return time.Time{}
	}
	return time.Now()
}

// Record adds one stage observation.
func (p *Profile) Record(stage string, start time.Time) {
	if p != nil {
		p.stages[stage] += time.Since(start)
		p.Counts[stage]++
	}
}

// Merge folds a worker profile into p.
func (p *Profile) Merge(worker *Profile) {
	for stage, duration := range worker.stages {
		p.stages[stage] += duration
		p.Counts[stage] += worker.Counts[stage]
	}
}

// Report prints the accumulated profile as one JSON line to stderr.
func (p *Profile) Report() {
	if p == nil {
		return
	}
	ms := map[string]float64{}
	for stage, duration := range p.stages {
		ms[stage] = float64(duration) / float64(time.Millisecond)
	}
	data, _ := json.Marshal(struct {
		TotalMS float64            `json:"totalMs"`
		StageMS map[string]float64 `json:"stageMs"`
		Counts  map[string]int     `json:"counts"`
	}{float64(time.Since(p.started)) / float64(time.Millisecond), ms, p.Counts})
	fmt.Fprintln(os.Stderr, "fc-compiler-profile", string(data))
}
