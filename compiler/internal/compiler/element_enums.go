package compiler

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"craftland/compiler/internal/dialect"
)

// elementEnumRequest describes one implicit builtin element-enum member
// referenced by project source.
type elementEnumRequest struct {
	typ, member string
	id, storage uint64
	lib         string
}

func (a *allocResult) setElementWitnesses(witnesses map[string]enumValue) error {
	a.elements = witnesses
	a.elementStorage = map[string]uint64{}
	for key, value := range witnesses {
		typ, _, _ := strings.Cut(key, ".")
		if previous := a.elementStorage[typ]; previous != 0 && previous != value.localType {
			return fmt.Errorf("inconsistent element storage type for %s", typ)
		}
		a.elementStorage[typ] = value.localType
	}
	return nil
}

var validEnumIdent = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

// requiredElementEnums scans the indexed source for implicit element-enum
// member chains (for example VFXType.FrozenGrenade). The numeric values
// come exclusively from the reviewed dialect table captured offline;
// nothing is spawned at runtime.
func requiredElementEnums(idx *ProjectIndex, bs *builtinSymbol) []elementEnumRequest {
	requests := map[string]elementEnumRequest{}
	r := idx.declarations
	if r == nil {
		r = newDeclarationRegistry(idx, bs, nil)
	}
	for _, fi := range idx.Files {
		for _, chain := range fi.RefChains {
			dot := strings.LastIndexByte(chain, '.')
			if dot < 1 || !validEnumIdent.MatchString(chain[dot+1:]) {
				continue
			}
			def, ok := r.external(fi.Path, builtinDeclaration, "enum", chain[:dot], true)
			if !ok || !validEnumIdent.MatchString(def.Name) || def.ElementType == "" || bs.EnumsByFile[def.file][def.Name] == 0 {
				continue
			}
			typ, member, lib := def.Name, chain[dot+1:], def.file
			if !filepath.IsLocal(lib) || filepath.Base(lib) != lib || !validEnumIdent.MatchString(strings.TrimSuffix(lib, ".fcc")) {
				continue
			}
			for _, field := range def.Members {
				if field.Name == member {
					requests[typ+"."+member] = elementEnumRequest{
						typ: typ, member: member, id: bs.EnumsByFile[lib][typ],
						storage: bs.TypesByName[def.ElementType], lib: lib,
					}
					break
				}
			}
		}
	}
	out := make([]elementEnumRequest, 0, len(requests))
	for _, r := range requests {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].typ+"."+out[i].member < out[j].typ+"."+out[j].member })
	return out
}

// resolveElementEnums resolves required implicit enum members from the
// dialect descriptor. Missing reviewed values fail closed with an error
// that names every missing key; no stock compiler process is spawned.
func resolveElementEnums(idx *ProjectIndex, bs *builtinSymbol, e *editorSnapshot, registry *dialect.Registry) (map[string]enumValue, error) {
	requests := requiredElementEnums(idx, bs)
	if len(requests) == 0 {
		return nil, nil
	}
	if registry == nil {
		var err error
		registry, err = dialect.DefaultRegistry()
		if err != nil {
			return nil, err
		}
	}
	d, err := registry.DescriptorFor(e.profile.Profile)
	if err != nil {
		return nil, err
	}
	out := map[string]enumValue{}
	var missing []string
	for _, r := range requests {
		key := r.typ + "." + r.member
		v, ok := dialect.LookupImplicitEnum(d, key)
		if !ok {
			missing = append(missing, key)
			continue
		}
		if v.Integer == 0 && !v.IsString && v.String == "" && v.Name == "" {
			missing = append(missing, key)
			continue
		}
		if v.Name == "" {
			v.Name = r.member
		}
		out[key] = enumValue{name: v.Name, integer: v.Integer, str: v.String, isString: v.IsString, localType: v.LocalType}
	}
	if len(missing) > 0 {
		return out, fmt.Errorf("missing reviewed implicit enum values in dialect %s: %s", d.ID, strings.Join(missing, ", "))
	}
	return out, nil
}
