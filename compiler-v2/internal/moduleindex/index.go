package moduleindex

import (
	"bufio"
	"os"
	"strings"
)

// Index holds module-exported symbol names extracted from .fcc/.fcg sources.
// Generic, best-effort (not full bind). Used as fallback when full module
// metadata is unavailable.
type Index struct {
	Enums map[string]map[string]bool // enum name -> member name -> true
}

func New() *Index { return &Index{Enums: map[string]map[string]bool{}} }

func (ix *Index) LoadFile(path string) error {
	f, err := os.Open(path)
	if err != nil { return err }
	defer f.Close()
	sc := bufio.NewScanner(f)
	// increase buffer for long lines
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)
	inEnum := ""
	brace := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if inEnum == "" {
			if strings.HasPrefix(line, "enum ") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "enum "))
				name := rest
				if i := strings.IndexAny(name, " \t{"); i >= 0 { name = name[:i] }
				if name != "" {
					inEnum = name
					if ix.Enums[inEnum] == nil { ix.Enums[inEnum] = map[string]bool{} }
					brace = strings.Count(line, "{") - strings.Count(line, "}")
					if brace <= 0 { inEnum = "" }
				}
			}
			continue
		}
		brace += strings.Count(line, "{") - strings.Count(line, "}")
		if strings.HasPrefix(line, "}") || brace <= 0 {
			inEnum = ""
			continue
		}
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "[") { continue }
		// member name is first ident
		name := line
		for i, r := range name {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				name = name[:i]
				break
			}
		}
		name = strings.TrimSpace(name)
		if name != "" { ix.Enums[inEnum][name] = true }
	}
	return sc.Err()
}

func (ix *Index) HasEnum(name string) bool { _, ok := ix.Enums[name]; return ok }
func (ix *Index) HasEnumMember(enumName, member string) bool {
	m, ok := ix.Enums[enumName]
	if !ok { return false }
	return m[member]
}
