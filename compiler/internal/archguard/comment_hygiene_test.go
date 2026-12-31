package archguard_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// archaeologyPatterns match milestone/provenance archaeology
// that must not live in comments: plan-stage tags, increment
// tags, audit-section tags, tour tags, generation lineage
// tags, and paths of the removed pre-cleanup snapshot tree.
// Comments must state the invariant, the failure mode, or the
// stock fact instead. Drift history belongs in git history
// and in the feature matrix, not beside the code.
var archaeologyPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bPhase [0-9]`),
	regexp.MustCompile(`\bInc[0-9]+\b`),
	regexp.MustCompile(`\baudit [0-9]`),
	regexp.MustCompile(`\btour T[0-9]+\b`),
	regexp.MustCompile(`\bV[123]\b`),
	regexp.MustCompile(`archived/`),
}

// TestCommentHygieneNoArchaeology scans AST comment groups in
// every Go file under the compiler module (production and
// tests). String literals are not comments and stay out of
// scope: rule provenance strings, fixture spellings, and
// vector-kind labels legitimately carry generation words.
func TestCommentHygieneNoArchaeology(t *testing.T) {
	root := compilerRoot(t)
	hits := 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "testdata" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		// The archguard package itself is scanned too, but its
		// pattern literals live in strings, not comments.
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if perr != nil {
			return perr
		}
		for _, group := range f.Comments {
			text := group.Text()
			for _, pat := range archaeologyPatterns {
				if loc := pat.FindStringIndex(text); loc != nil {
					pos := fset.Position(group.Pos())
					t.Errorf("%s:%d: archaeology %q in comment; state the invariant, failure mode, or stock fact instead", filepath.ToSlash(p), pos.Line, pat.FindString(text))
					hits++
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if hits == 0 {
		t.Log("comment hygiene: no archaeology patterns in compiler comments")
	}
}
