package backend

import (
	"bytes"
	"encoding/json"
	"path/filepath"

	"craftland/compiler/internal/sema"
)

// Symbol index export for editor consumers (hover,
// completion, definition, rename preview). Schema v1:
//
//	{"version":1,"count":N,"symbols":[
//	  {"id":"<canonical SymbolID>","module":"...",
//	   "kind":"func","owner":"Main","name":"Bump",
//	   "path":"<abs slash path>","line":N,"column":N,
//	   "static":bool,"platform":"any|client|server",
//	   "deprecated":bool,"preview":bool,
//	   "paramCount":N,"hasResult":bool}]}
//
// Line/column are 0-based (LSP convention), unlike the
// stock text diagnostics. Entries keep registry order,
// which is deterministic for a given input set.
func RenderSymbolIndexJSON(entries []sema.IndexEntry, dir string) string {
	type item struct {
		ID         string `json:"id"`
		Module     string `json:"module"`
		Kind       string `json:"kind"`
		Owner      string `json:"owner"`
		Name       string `json:"name"`
		Path       string `json:"path"`
		Line       int    `json:"line"`
		Column     int    `json:"column"`
		Static     bool   `json:"static"`
		Platform   string `json:"platform"`
		Deprecated bool   `json:"deprecated"`
		Preview    bool   `json:"preview"`
		ParamCount int    `json:"paramCount"`
		HasResult  bool   `json:"hasResult"`
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		p := e.Path
		if dir != "" && p != "" && !filepath.IsAbs(p) {
			if abs, err := filepath.Abs(filepath.Join(dir, p)); err == nil {
				p = filepath.ToSlash(abs)
			}
		}
		items = append(items, item{
			ID: e.ID, Module: e.Module, Kind: e.Kind, Owner: e.Owner,
			Name: e.Name, Path: p, Line: e.Line, Column: e.Column,
			Static: e.Static, Platform: e.Platform,
			Deprecated: e.Deprecated, Preview: e.Preview,
			ParamCount: e.ParamCount, HasResult: e.HasResult,
		})
	}
	doc := struct {
		Version int    `json:"version"`
		Count   int    `json:"count"`
		Symbols []item `json:"symbols"`
	}{Version: 1, Count: len(items), Symbols: items}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(doc)
	return buf.String()
}
