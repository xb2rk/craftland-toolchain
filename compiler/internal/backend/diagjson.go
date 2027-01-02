package backend

import (
	"bytes"
	"encoding/json"

	"craftland/compiler/internal/contract"
)

// Structured diagnostics for editor/tooling consumers
// (extension Problems pane, LSP). One document per
// compile; the default text rendering in stockdiag.go is
// unchanged and remains the only format the Studio slot
// uses. Schema v1:
//
//	{"version":1,"ok":bool,"error":"<fatal load error>",
//	 "totalErrors":N,"totalWarnings":M,
//	 "diagnostics":[{"severity":"error|warning",
//	   "code":"Error_<Code>|"" (empty when unmapped or
//	    syntax/warning), "rule":"...", "kind":"...",
//	   "phase":"...", "message":"...",
//	   "path":"<abs slash path>|"" if unspanned,
//	   "line":<1-based line as stock prints, 0 if unspanned>,
//	   "column":<0-based column as stock prints>,
//	   "startByte":N,"endByte":N,
//	   "syntax":bool (frontend lex/parse)}]}
//
// Ordering matches the text renderer (span, then
// rule/kind/message) but WITHOUT the stock 20-error cap
// and without the per-file syntax cascade dedupe: editors
// render their own lists and need the complete bag.
func RenderDiagnosticsJSON(diags []contract.Diagnostic, dir string, ok bool) string {
	return renderDiagJSON(diagJSONDoc{
		Version:     1,
		OK:          ok,
		Diagnostics: diagJSONItems(diags, dir),
	})
}

// RenderDiagnosticsErrorJSON renders a fatal load/compile
// failure that never produced a diagnostics bag.
func RenderDiagnosticsErrorJSON(message string) string {
	doc := diagJSONDoc{Version: 1, OK: false, Error: message, Diagnostics: []diagJSONItem{}}
	return renderDiagJSON(doc)
}

type diagJSONDoc struct {
	Version       int            `json:"version"`
	OK            bool           `json:"ok"`
	Error         string         `json:"error,omitempty"`
	TotalErrors   int            `json:"totalErrors"`
	TotalWarnings int            `json:"totalWarnings"`
	Diagnostics   []diagJSONItem `json:"diagnostics"`
}

type diagJSONItem struct {
	Severity  string `json:"severity"`
	Code      string `json:"code"`
	Rule      string `json:"rule"`
	Kind      string `json:"kind"`
	Phase     string `json:"phase"`
	Message   string `json:"message"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	StartByte int    `json:"startByte"`
	EndByte   int    `json:"endByte"`
	Syntax    bool   `json:"syntax"`
}

func diagJSONItems(diags []contract.Diagnostic, dir string) []diagJSONItem {
	shown := sortedAllDiagnostics(diags)
	items := make([]diagJSONItem, 0, len(shown))
	for _, d := range shown {
		it := diagJSONItem{
			Severity: string(d.Severity),
			Rule:     string(d.Rule),
			Kind:     string(d.Kind),
			Phase:    string(d.Phase),
			Message:  d.Message,
			Syntax:   IsSyntaxDiagnostic(d) && d.Severity == contract.SeverityError,
		}
		if code, ok := StockErrorCode(d); ok {
			it.Code = code
		}
		if p, spanned := locationAbsPath(d, dir); spanned && d.Span.StartLine > 0 {
			it.Path = p
			it.Line = d.Span.StartLine
			it.Column = d.Span.StartCol - 1
			if it.Column < 0 {
				it.Column = 0
			}
			it.StartByte = d.Span.StartByte
			it.EndByte = d.Span.EndByte
		}
		items = append(items, it)
	}
	return items
}

func renderDiagJSON(doc diagJSONDoc) string {
	totals(&doc)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(doc)
	return buf.String()
}

func totals(doc *diagJSONDoc) {
	if doc.Diagnostics == nil {
		doc.Diagnostics = []diagJSONItem{}
	}
	for _, it := range doc.Diagnostics {
		switch it.Severity {
		case string(contract.SeverityError):
			doc.TotalErrors++
		case string(contract.SeverityWarning):
			doc.TotalWarnings++
		}
	}
}
