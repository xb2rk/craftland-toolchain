package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type bundleProfile struct {
	started time.Time
	stages  map[string]time.Duration
	counts  map[string]int
}

func startBundleProfile() *bundleProfile {
	if os.Getenv("FC_COMPILER_PROFILE") == "" {
		return nil
	}
	return &bundleProfile{time.Now(), map[string]time.Duration{}, map[string]int{}}
}

func (p *bundleProfile) start() time.Time {
	if p == nil {
		return time.Time{}
	}
	return time.Now()
}

func (p *bundleProfile) record(stage string, start time.Time) {
	if p != nil {
		p.stages[stage] += time.Since(start)
		p.counts[stage]++
	}
}

func (p *bundleProfile) merge(worker *bundleProfile) {
	for stage, duration := range worker.stages {
		p.stages[stage] += duration
		p.counts[stage] += worker.counts[stage]
	}
}

func (p *bundleProfile) report() {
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
	}{float64(time.Since(p.started)) / float64(time.Millisecond), ms, p.counts})
	fmt.Fprintln(os.Stderr, "fc-compiler-profile", string(data))
}
