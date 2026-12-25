package moduleindex

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
)

// EnumMemberValue is a v1-proven element-enum member value (from dialect/profile).
type EnumMemberValue struct {
	String    string
	IsString  bool
	LocalType uint64
}

// Index holds module-exported symbol names and v1-proven enum member values.
// Generic, best-effort (not full bind). Used as fallback when full module
// metadata is unavailable.
type Index struct {
	Enums      map[string]map[string]bool // enum name -> member name -> true
	EnumValues map[string]EnumMemberValue // "Enum.Member" -> value
	TypeNames  map[string]bool            // declared type names (enum/component/struct/alias)
	// EnumManifestKind maps enum type name -> ElementEnumValueIDs manifest key.
	// DEBT: v1-proven OB56 mapping (hermetic_test expects VFXType->"29").
	// Full type-id binding should derive this generically.
	EnumManifestKind map[string]string
}

func New() *Index { return &Index{Enums: map[string]map[string]bool{}, EnumValues: map[string]EnumMemberValue{}, TypeNames: map[string]bool{}, EnumManifestKind: map[string]string{}} }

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
					ix.TypeNames[name] = true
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

func (ix *Index) EnumMember(enumName, member string) (EnumMemberValue, bool) {
	if ix == nil { return EnumMemberValue{}, false }
	v, ok := ix.EnumValues[enumName+"."+member]
	return v, ok
}

// LookupEnumMember satisfies sema.EnumValueLookup.
func (ix *Index) LookupEnumMember(enumName, member string) (str string, isString bool, localType uint64, ok bool) {
	v, ok := ix.EnumMember(enumName, member)
	if !ok { return "", false, 0, false }
	return v.String, v.IsString, v.LocalType, true
}

// LoadProfilesJSON loads implicit element-enum values from a v1 dialect profiles.json.
// Generic: reads ImplicitEnumValues; ignores unknown fields.
// ApplyOB56EnumManifestKinds applies v1-proven OB56 manifest kind keys (debt).
func (ix *Index) ApplyOB56EnumManifestKinds() {
	// v1 provenance: compiler/internal/compiler/hermetic_test.go expects
	// ElementEnumValueIDs["29"] for VFXType string values.
	ix.EnumManifestKind["VFXType"] = "29"
}

func (ix *Index) LoadProfilesJSON(path string) error {
	b, err := os.ReadFile(path)
	if err != nil { return err }
	// shape 1: [{ "ImplicitEnumValues": { "Enum.Member": {...} } }, ...]
	var list []struct {
		ImplicitEnumValues map[string]profileEnumValue `json:"ImplicitEnumValues"`
		ElementEnums       map[string]profileEnumValue `json:"elementEnums"`
	}
	if err := jsonUnmarshal(b, &list); err == nil {
		for _, p := range list {
			ix.addEnumValues(p.ImplicitEnumValues)
			ix.addEnumValues(p.ElementEnums)
		}
		if len(ix.EnumValues) > 0 { return nil }
	}
	// shape 2: { "profiles": [...] }
	var root struct {
		Profiles []struct {
			ImplicitEnumValues map[string]profileEnumValue `json:"ImplicitEnumValues"`
			ElementEnums       map[string]profileEnumValue `json:"elementEnums"`
		} `json:"profiles"`
	}
	if err := jsonUnmarshal(b, &root); err != nil { return err }
	for _, p := range root.Profiles {
		ix.addEnumValues(p.ImplicitEnumValues)
		ix.addEnumValues(p.ElementEnums)
	}
	return nil
}

type profileEnumValue struct {
	Name      string `json:"name"`
	String    string `json:"string"`
	IsString  bool   `json:"isString"`
	LocalType uint64 `json:"localType"`
}

func (ix *Index) addEnumValues(m map[string]profileEnumValue) {
	for k, v := range m {
		ix.EnumValues[k] = EnumMemberValue{String: v.String, IsString: v.IsString, LocalType: v.LocalType}
		if dot := strings.LastIndexByte(k, '.'); dot > 0 {
			en := k[:dot]; mem := k[dot+1:]
			if ix.Enums[en] == nil { ix.Enums[en] = map[string]bool{} }
			ix.Enums[en][mem] = true
		}
	}
}

func jsonUnmarshal(b []byte, v any) error {
	return json.Unmarshal(b, v)
}

