//go:build oracle

// TestEmitOracle is a test-only grammar oracle. It is never compiled into the
// production compiler binary: run it with `-tags oracle` from
// lab/grammar-oracle/run.sh to produce expected accept/reject + rule inventory
// for compiler-v2's matrix.json.
package antlroracle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/syntax"
)

type oracleRow struct {
	Path      string   `json:"path"`
	SHA256    string   `json:"sha256"`
	Accept    bool     `json:"accept"`
	Errs      int      `json:"errs"`
	RuleHash  string   `json:"rule_hash"`
	RuleCount int      `json:"rule_count"`
	Rules     []string `json:"rules,omitempty"`
}

func TestEmitOracle(t *testing.T) {
	root := os.Getenv("ORACLE_ROOT")
	out := os.Getenv("ORACLE_OUT")
	if root == "" || out == "" {
		t.Skip("set ORACLE_ROOT and ORACLE_OUT to emit oracle rows")
	}
	var paths []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".fcg" && ext != ".fcc" && ext != ".fcgt" {
			return nil
		}
		if strings.EqualFold(d.Name(), "StringCollection.json") {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	enc := json.NewEncoder(f)
	var s Source
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s = Source{} // fresh recognizer per file: parser state must not leak
		tree, errs := s.Parse(string(data))
		node := syntax.Build(tree, s.RuleNames())
		counts := map[string]int{}
		collectRules(node, counts)
		rules := make([]string, 0, len(counts))
		for name := range counts {
			rules = append(rules, name)
		}
		sort.Strings(rules)
		sum := sha256.New()
		var total int
		for _, name := range rules {
			total += counts[name]
			_, _ = sum.Write([]byte(name))
			_, _ = sum.Write([]byte{':'})
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		fileSum := sha256.Sum256(data)
		row := oracleRow{
			Path: filepath.ToSlash(rel), SHA256: hex.EncodeToString(fileSum[:]),
			Accept: errs == 0, Errs: errs,
			RuleHash: hex.EncodeToString(sum.Sum(nil)), RuleCount: total,
		}
		if os.Getenv("ORACLE_FULL_RULES") == "1" {
			row.Rules = rules
		}
		if err := enc.Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("oracle emitted %d rows to %s", len(paths), out)
}

func collectRules(n *syntax.Node, out map[string]int) {
	if n == nil {
		return
	}
	if n.Kind != syntax.KindNone && n.Kind != syntax.KindError {
		out[n.Kind.String()]++
	}
	for _, c := range n.Children {
		collectRules(c, out)
	}
}
