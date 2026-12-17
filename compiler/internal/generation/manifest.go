package generation

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/pathutil"
)

// The blob name contains a compiler prefix before the base64 source path.
func BlobSourcePath(name string) string {
	s := strings.TrimSuffix(name, ExtFCCB)
	for len(s)%4 != 0 {
		s += "="
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	source := string(b)
	if i := strings.Index(source, "./"); i >= 0 {
		return source[i:]
	}
	return source
}

// Resource graph keys can be absent from the compiler TypeMap. Only
// empty EResKey declarations with a unique positive ID and name qualify.
func ResourceKeyIDs(dir string) map[uint64]string {
	var doc struct {
		FileSpaces []struct {
			Path   string
			Symbol struct {
				Enums []struct {
					Name  string
					ID    int64
					Items []json.RawMessage
				}
			}
		}
	}
	if json.Unmarshal(pathutil.ReadFileBytes(filepath.Join(dir, EditorGenSymbolName)), &doc) != nil {
		return nil
	}
	ids := map[uint64]string{}
	names := map[string]int{}
	counts := map[uint64]int{}
	for _, fs := range doc.FileSpaces {
		for _, e := range fs.Symbol.Enums {
			if e.ID <= 0 {
				continue
			}
			id := uint64(e.ID)
			counts[id]++
			names[e.Name]++
			if fs.Path == "EditorGenLib.fcc" && strings.HasPrefix(e.Name, "EResKey") && len(e.Name) > len("EResKey") && e.Items != nil && len(e.Items) == 0 {
				ids[id] = e.Name
			}
		}
	}
	for id, name := range ids {
		if counts[id] != 1 || names[name] != 1 {
			delete(ids, id)
		}
	}
	return ids
}
