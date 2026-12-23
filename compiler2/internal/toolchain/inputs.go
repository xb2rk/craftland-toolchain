package toolchain

import (
	"path/filepath"

	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/source"
)

// PreparedInputs builds the contract snapshot for one compile from
// this Generation and the already-loaded source.Manager. It is pure
// assembly of already-harvested values — no I/O — so Session loading
// reads every input file exactly once across the whole pipeline.
func (g *Generation) PreparedInputs(cfg config.Config, mgr *source.Manager) contract.PreparedInputs {
	kind := cfg.Kind
	if kind == "" {
		kind = contract.Preview
	}
	var sources []contract.SourceFile
	var editorFiles []contract.SourceFile
	if mgr != nil {
		for _, f := range mgr.AssetsFiles() {
			sources = append(sources, contract.SourceFile{Path: f.Path, SHA256: f.Digest, Size: f.Size})
		}
		for _, f := range mgr.EditorGenFiles() {
			editorFiles = append(editorFiles, contract.SourceFile{Path: f.Path, SHA256: f.Digest, Size: f.Size})
		}
	}
	semantic := ""
	if g.Editor != nil {
		semantic = g.Editor.SemanticDigest
	}
	return contract.PreparedInputs{
		ProjectID:            filepath.Base(filepath.Clean(cfg.ProjectRoot)),
		Kind:                 kind,
		DialectID:            g.Descriptor.ID,
		WireSchema:           g.Descriptor.WireSchema,
		Compiler:             g.Hashes.Compiler,
		Libraries:            g.Hashes.Libraries,
		Mirror:               g.Hashes.Mirror,
		MetaTypeMap:          g.Hashes.MetaTypeMap,
		ProfileHash:          g.ProfileHash,
		RegistryHash:         g.RegistryHash,
		Seed:                 g.Seed,
		EffectiveSeed:        g.EffectiveSeed,
		Debug:                cfg.Debug,
		Optimize:             cfg.Optimize,
		Sources:              sources,
		EditorGenFiles:       editorFiles,
		EditorSemanticDigest: semantic,
	}
}
