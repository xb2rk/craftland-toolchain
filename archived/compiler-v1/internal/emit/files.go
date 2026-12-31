package emit

import (
	"encoding/json"
	"fmt"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

// materializeFiles encodes the compiled graph/assembly blobs and the
// ScriptManifest into the in-memory Studio output tree. It performs the
// same pre-write checks the disk path performs and never writes files.
func (b *Builder) MaterializeFiles() (map[string][]byte, error) {
	if len(b.Diagnostics) != 0 {
		return nil, fmt.Errorf("%d unresolved diagnostics", len(b.Diagnostics))
	}
	if len(b.graphs) == 0 {
		return nil, fmt.Errorf("empty graph inventory")
	}
	d, err := buildDependencyIndex(b.assemblies, b.Editor, b.bindings)
	if err != nil {
		return nil, err
	}
	if err := validatePropertyRows(b.manifest, d); err != nil {
		return nil, err
	}
	if err := b.validateGraphLinks(); err != nil {
		return nil, err
	}
	files := make(map[string][]byte, len(b.assemblies)+len(b.graphs)+1)
	for _, group := range []struct {
		schema, suffix string
		blobs          map[string]*wire.Msg
		encoded        map[string][]byte
	}{
		{"Assembly", ".fccb", b.assemblies, b.assemblyBytes}, {"Graph", "", b.graphs, b.graphBytes},
	} {
		for file, m := range group.blobs {
			id, err := b.Editor.BlobID(file)
			if err != nil {
				return nil, err
			}
			bytes := group.encoded[file]
			if bytes == nil {
				bytes, err = wire.EncodeCandidate(m, group.schema)
				if err != nil {
					return nil, err
				}
			}
			files[id+group.suffix] = wire.WrapBlob(bytes)
		}
	}
	manifest, err := json.MarshalIndent(b.manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	files[ScriptManifestFileName] = append(manifest, '\n')
	return files, nil
}

// ScriptManifestFileName is the Studio-visible manifest file name.
const ScriptManifestFileName = "ScriptManifest.json"

func ParseScriptManifest(data []byte) (ScriptManifest, error) {
	var m ScriptManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	return m, nil
}

func SourceKeyFromDisplay(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "Assets/")
	return p
}
