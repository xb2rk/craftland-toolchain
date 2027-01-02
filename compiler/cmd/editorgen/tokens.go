package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/lexer"
)

// Token dump mode (-tokens): the differential contract for
// other implementations of the FC lexer (the TypeScript
// scanner in craftland-extension). The dump is faithful to
// lexer.Lex output — every token including synthesized EOS
// and the final EOF, with numeric kind values in declaration
// order (reordering lexer.Kind constants breaks fixtures
// deliberately). Trivia is not dumped: byte spans plus the
// source reconstruct it.
type tokenDump struct {
	Version     int             `json:"version"`
	Path        string          `json:"path"`
	Tokens      []tokenDumpItem `json:"tokens"`
	Diagnostics []tokenDumpDiag `json:"diagnostics"`
	Toolchain   string          `json:"toolchainCommit,omitempty"`
}

type tokenDumpItem struct {
	Kind      int    `json:"kind"`
	Text      string `json:"text"`
	StartByte int    `json:"startByte"`
	EndByte   int    `json:"endByte"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
}

type tokenDumpDiag struct {
	Message   string `json:"message"`
	StartByte int    `json:"startByte"`
	EndByte   int    `json:"endByte"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
}

func dumpTokens(path string, w io.Writer) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	displayPath := filepath.ToSlash(path)
	toks, diags := lexer.Lex(contract.FileID(1), displayPath, data, nil)
	doc := tokenDump{
		Version:     1,
		Path:        displayPath,
		Tokens:      make([]tokenDumpItem, 0, len(toks)),
		Diagnostics: make([]tokenDumpDiag, 0, len(diags)),
	}
	if commit := os.Getenv("CRAFTLAND_TOOLCHAIN_COMMIT"); commit != "" {
		doc.Toolchain = commit
	}
	for _, t := range toks {
		doc.Tokens = append(doc.Tokens, tokenDumpItem{
			Kind:      int(t.Kind),
			Text:      t.Text,
			StartByte: t.Span.StartByte,
			EndByte:   t.Span.EndByte,
			Line:      t.Span.StartLine,
			Column:    t.Span.StartCol,
		})
	}
	for _, d := range diags {
		doc.Diagnostics = append(doc.Diagnostics, tokenDumpDiag{
			Message:   d.Message,
			StartByte: d.Span.StartByte,
			EndByte:   d.Span.EndByte,
			Line:      d.Span.StartLine,
			Column:    d.Span.StartCol,
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return fmt.Errorf("encode token dump: %w", err)
	}
	return nil
}
