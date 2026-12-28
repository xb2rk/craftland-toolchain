package assembly

import (
	"fmt"
	"sort"

	"craftland/compiler-v3/internal/wire"
)

const (
	ManifestName = ManifestFileName
	graphSchema  = "Graph"
)

type OutputMode uint8

const (
	ModeGraphOnly OutputMode = iota
	ModeKeepName
	ModeMetadata
	ModeGraphManifest
	ModeKeepNameManifest
	ModeMetadataManifest
)

type GraphFile struct {
	DisplayPath string
	SourcePath  string
	Msg         *wire.Msg
	Encoded     []byte
}

type AssemblyFile struct {
	DisplayPath string
	SourcePath  string
	Msg         *wire.Msg
	Encoded     []byte
}

type Bundle struct {
	Files map[string][]byte
}

func Materialize(graphs []GraphFile, assemblies []AssemblyFile, manifest []byte, prefix []byte, mode OutputMode) (Bundle, error) {
	files := make(map[string][]byte, len(graphs)*2+1)
	seen := make(map[string]string, len(graphs))
	for _, g := range graphs {
		if g.DisplayPath == "" {
			return Bundle{}, fmt.Errorf("assembly: empty graph display path")
		}
		id := GraphID(g.DisplayPath, prefix)
		if prev, dup := seen[id]; dup {
			return Bundle{}, fmt.Errorf("assembly: duplicate graph id for %q and %q", prev, g.DisplayPath)
		}
		seen[id] = g.DisplayPath
		msg := g.Msg
		if mode == ModeMetadata {
			msg = metadataGraph(msg)
		}
		payload := g.Encoded
		if payload == nil {
			payload = wire.EncodeMsg(msg, graphSchema)
		}
		name := id
		switch mode {
		case ModeKeepName:
			name = baseNameNoExt(g.SourcePath)
			if name == "" {
				name = baseNameNoExt(g.DisplayPath)
			}
		case ModeMetadata:
			name = id
		default:
			name = id
		}
		if name == "" {
			return Bundle{}, fmt.Errorf("assembly: empty output name for %q", g.DisplayPath)
		}
		if prev, dup := files[name]; dup {
			_ = prev
			return Bundle{}, fmt.Errorf("assembly: duplicate output name %q for %q", name, g.DisplayPath)
		}
		files[name] = wire.WrapBlob(payload)
		if mode == ModeKeepName {
			jsonName := name + ".json"
			if _, dup := files[jsonName]; dup {
				return Bundle{}, fmt.Errorf("assembly: duplicate output name %q for %q", jsonName, g.DisplayPath)
			}
			j, err := ExportJSON(g.Msg, graphSchema)
			if err == nil {
				files[name+".json"] = j
			}
		}
	}
	for _, a := range assemblies {
		if a.DisplayPath == "" {
			return Bundle{}, fmt.Errorf("assembly: empty assembly display path")
		}
		id := GraphID(a.DisplayPath, prefix)
		payload := a.Encoded
		if payload == nil {
			payload = wire.EncodeMsg(a.Msg, "Assembly")
		}
		name := id + ".fccb"
		if _, dup := files[name]; dup {
			return Bundle{}, fmt.Errorf("assembly: duplicate output name %q for %q", name, a.DisplayPath)
		}
		files[name] = wire.WrapBlob(payload)
	}

	switch mode {
	case ModeGraphManifest, ModeKeepNameManifest, ModeMetadataManifest:
		files[ManifestName] = manifest
	case ModeGraphOnly, ModeKeepName, ModeMetadata:
		// no ScriptManifest.json unless -g (REA: -g independent gate)
	default:
		// keep conservative: no manifest unless explicitly requested
	}
	
	return Bundle{Files: files}, nil
}

func stripField(m *wire.Msg, field int) *wire.Msg {
	if m == nil {
		return nil
	}
	out := &wire.Msg{V: make(map[int][]any, len(m.V)), U: append([]wire.RawField(nil), m.U...)}
	for k, vs := range m.V {
		if k == field {
			continue
		}
		out.V[k] = vs
	}
	return out
}

func (b Bundle) Names() []string {
	out := make([]string, 0, len(b.Files))
	for k := range b.Files {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func metadataGraph(m *wire.Msg) *wire.Msg {
	if m == nil {
		return nil
	}
	out := &wire.Msg{V: make(map[int][]any, len(m.V)), U: append([]wire.RawField(nil), m.U...)}
	for k, vs := range m.V {
		// Stock -m evidence (S002): keeps ID, Functions, Name, declare; drops Rules/Variables.
		switch k {
		case wire.GraphFieldRules, wire.GraphFieldVariables:
			continue
		case wire.GraphFieldFunctions:
			fnOut := make([]any, 0, len(vs))
			for _, v := range vs {
				fn, ok := v.(*wire.Msg)
				if !ok {
					fnOut = append(fnOut, v)
					continue
				}
				fnOut = append(fnOut, metadataFunc(fn))
			}
			out.V[k] = fnOut
		default:
			out.V[k] = vs
		}
	}
	return out
}

func metadataFunc(m *wire.Msg) *wire.Msg {
	if m == nil {
		return nil
	}
	// Stock -m evidence (S002): keeps ID,Name,Type,Params,DefParamInfos,ReturnType;
	// drops SubCallerData,UseUpvalue,ParamTypes.
	out := &wire.Msg{V: make(map[int][]any, len(m.V)), U: append([]wire.RawField(nil), m.U...)}
	for k, vs := range m.V {
		switch k {
		case wire.FuncCallerFieldID,
			wire.FuncCallerFieldName,
			wire.FuncCallerFieldType,
			wire.FuncCallerFieldParams,
			wire.FuncCallerFieldDefParamInfos,
			wire.FuncCallerFieldReturnType:
			out.V[k] = vs
		default:
			// drop (SubCallerData, UseUpvalue, ParamTypes, and unknowns not evidenced)
		}
	}
	return out
}

func baseNameNoExt(p string) string {
	// local helper to avoid stringly path rules outside assembly; callers pass source path.
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			p = p[i+1:]
			break
		}
	}
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '.' {
			return p[:i]
		}
	}
	return p
}
