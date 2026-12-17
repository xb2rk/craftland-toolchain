package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	wire "craftland/compiler/internal/compwire"
)

// materializeFiles encodes the compiled graph/assembly blobs and the
// ScriptManifest into the in-memory Studio output tree. It performs the
// same pre-write checks the disk path performs and never writes files.
func (b *labBundle) materializeFiles() (map[string][]byte, error) {
	if len(b.diagnostics) != 0 {
		return nil, fmt.Errorf("%d unresolved diagnostics", len(b.diagnostics))
	}
	if len(b.graphs) == 0 {
		return nil, fmt.Errorf("empty graph inventory")
	}
	d, err := buildDependencyIndex(b.assemblies, b.editor, b.bindings)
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
	}{
		{"Assembly", ".fccb", b.assemblies}, {"Graph", "", b.graphs},
	} {
		for file, m := range group.blobs {
			id, err := b.editor.blobID(file)
			if err != nil {
				return nil, err
			}
			bytes, err := encodeCandidate(m, group.schema)
			if err != nil {
				return nil, err
			}
			files[id+group.suffix] = wire.WrapBlob(bytes)
		}
	}
	manifest, err := json.MarshalIndent(b.manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	files[scriptManifestFileName] = append(manifest, '\n')
	return files, nil
}

const scriptManifestFileName = "ScriptManifest.json"

func writeFile(dir, name string, data []byte) error {
	return os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func writeBundleFiles(stage string, files map[string][]byte) error {
	for name, data := range files {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return fmt.Errorf("invalid output file name %q", name)
		}
		if err := writeFile(stage, name, data); err != nil {
			return err
		}
	}
	return nil
}
