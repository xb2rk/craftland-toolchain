package sema

import (
	"fmt"
	"sort"
)

// ElementKind is the closed set of carrier representations for element-enum
// values (V1 alloc/enumvalue.go:8); no map[any]bool is ever used.
type ElementKind uint8

const (
	ElementInt ElementKind = iota + 1
	ElementString
	ElementLiteral
)

// ElementValue is one witnessed element-enum value with its local type ID.
type ElementValue struct {
	Kind      ElementKind
	Int       int64
	Str       string
	Literal   string
	Carrier   string
	LocalType uint64
}

func (v ElementValue) Key() string {
	switch v.Kind {
	case ElementInt:
		return fmt.Sprintf("i:%d:%d", v.Int, v.LocalType)
	case ElementString:
		return fmt.Sprintf("s:%s:%d", v.Str, v.LocalType)
	case ElementLiteral:
		return fmt.Sprintf("l:%s:%s:%d", v.Carrier, v.Literal, v.LocalType)
	}
	return ""
}

// Facts records per-file enum/component/property/element evidence.
type Facts struct {
	Enums      map[string]bool
	Components map[string]bool
	Events     map[string]bool
	Properties map[string]bool
	Elements   map[string]map[string]ElementValue // enum -> key -> value
}

func NewFacts() Facts {
	return Facts{
		Enums:      map[string]bool{},
		Components: map[string]bool{},
		Events:     map[string]bool{},
		Properties: map[string]bool{},
		Elements:   map[string]map[string]ElementValue{},
	}
}

// AddElement fails closed on conflicting LocalType or carrier for one enum.
func (f Facts) AddElement(enum string, v ElementValue) error {
	if enum == "" || v.Kind == 0 {
		return nil
	}
	if f.Elements[enum] == nil {
		f.Elements[enum] = map[string]ElementValue{}
	}
	key := v.Key()
	if old, ok := f.Elements[enum][key]; ok {
		if old.LocalType != v.LocalType || old.Kind != v.Kind {
			return fmt.Errorf("sema: conflicting element witness for %s", enum)
		}
		return nil
	}
	f.Elements[enum][key] = v
	return nil
}

// SortedElements returns deterministic witness keys for one enum.
func (f Facts) SortedElements(enum string) []string {
	out := make([]string, 0, len(f.Elements[enum]))
	for k := range f.Elements[enum] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
