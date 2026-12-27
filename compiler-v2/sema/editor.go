package sema

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/parser"
)

type editorSymbols struct {
	NameSpace struct {
		UIDSeed uint64 `json:"UIDSeed"`
	} `json:"NameSpace"`
	FileSpaces []struct {
		Path   string `json:"Path"`
		Symbol struct {
			Graphs []struct {
				Name string `json:"Name"`
			} `json:"Graphs"`
			Enums []struct {
				Name  string `json:"Name"`
				ID    int64  `json:"ID"`
				Items []struct {
					Name  string          `json:"Name"`
					Value json.RawMessage `json:"Value"`
				} `json:"Items"`
			} `json:"Enums"`
			Events []struct {
				Name string `json:"Name"`
			} `json:"Events"`
		} `json:"Symbol"`
	} `json:"FileSpaces"`
}

func (ix *Registry) loadEditorGen(files []Input) error {
	var symbol *Input
	for i := range files {
		if strings.EqualFold(editorBase(files[i].Path), "EditorGenSymbol.json") {
			symbol = &files[i]
			break
		}
	}
	if symbol != nil {
		var doc editorSymbols
		if err := json.Unmarshal(symbol.Bytes, &doc); err != nil {
			return err
		}
		for _, fs := range doc.FileSpaces {
			for _, g := range fs.Symbol.Graphs {
				ix.EditorGraphs[g.Name] = true
			}
			for _, e := range fs.Symbol.Events {
				ix.Events[e.Name] = true
				ix.Callables[e.Name] = true
			}
			for _, e := range fs.Symbol.Enums {
				if e.ID > 0 {
					ix.EditorTypes[e.Name] = uint64(e.ID)
				}
				if _, ok := ix.EnumBases[e.Name]; !ok {
					ix.EnumBases[e.Name] = ""
				}
				for _, item := range e.Items {
					var str string
					var num int64
					if err := json.Unmarshal(item.Value, &str); err == nil {
						if ix.EnumItems[e.Name] == nil {
							ix.EnumItems[e.Name] = map[string]ElementValue{}
						}
						ix.EnumItems[e.Name][item.Name] = ElementValue{Kind: ElementString, Str: str}
						if ix.EnumBases[e.Name] == "" {
							ix.EnumBases[e.Name] = "string"
						}
					} else if err := json.Unmarshal(item.Value, &num); err == nil {
						if ix.EnumItems[e.Name] == nil {
							ix.EnumItems[e.Name] = map[string]ElementValue{}
						}
						ix.EnumItems[e.Name][item.Name] = ElementValue{Kind: ElementInt, Int: num}
					}
				}
			}
		}
	}
	for _, in := range files {
		if !strings.EqualFold(filepath.Ext(in.Path), ".fcc") {
			continue
		}
		pf, diags := parser.Parse(in.Bytes, 1)
		if len(diags) != 0 || pf == nil {
			continue
		}
		for _, d := range pf.Decls {
			if e, ok := d.(*ast.EnumDecl); ok {
				if carrier := enumCarrier(e); carrier != "" {
					ix.EnumBases[e.Name] = carrier
				} else if _, exists := ix.EnumBases[e.Name]; !exists {
					ix.EnumBases[e.Name] = "int"
				}
			}
		}
		ix.recordFile(pf.Decls, OriginEditorGen, editorBase(in.Path))
	}
	for name, storage := range ix.EnumBases {
		if _, exists := ix.Types[name]; !exists {
			r := TypeRef{Name: name, Carrier: storage}
			ix.Types[name] = TypeInfo{Name: name, Kind: DeclEnum, Storage: storage, Ref: &r}
		}
	}
	for name := range ix.EditorGraphs {
		if _, exists := ix.Types[name]; !exists {
			r := TypeRef{Name: name}
			ix.Types[name] = TypeInfo{Name: name, Kind: DeclGraph, Ref: &r}
		}
	}
	return nil
}

func enumCarrier(d *ast.EnumDecl) string {
	for _, m := range d.Members {
		if m.Value == nil {
			continue
		}
		switch m.Value.Kind {
		case ast.LitString:
			return "string"
		case ast.LitFloat:
			return "float"
		case ast.LitBool:
			return "bool"
		case ast.LitColor:
			return "Color"
		case ast.LitInt:
			return "int"
		}
	}
	return ""
}

func editorBase(p string) string {
	i := strings.LastIndexAny(p, "/\\")
	return p[i+1:]
}

func graphNameOf(f *ast.File) string {
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GraphDecl); ok {
			return g.Name
		}
	}
	return ""
}
