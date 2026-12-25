package compare

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"craftland/compiler-v2/internal/wire"
)

// FCCBSummary is a partial, fact-backed semantic view of a stock .fccb.
// Confirmed: f2 envelope -> f5 display path, f1 TypeTree payload.
// TypeTree decoded via stock schema (data-driven); numeric IDs ignored for
// semantic parity because v2 uses deterministic IDs (DEBT-M4B-010) while stock
// uses editor-runtime IDs.
type FCCBSummary struct {
	Path     string
	F1SHA256 string
	F1Size   int
	Types    []TypeSummary
	Props    []PropSummary
	Comps    []CompSummary
}

type TypeSummary struct {
	Name      string
	Declare   uint64
	BaseCount int
	Accept    []uint64
}

type PropSummary struct {
	Name   string
	TypeID uint64
	Attr   uint64
}

type CompSummary struct {
	PropCount int
}

func ExtractFCCBSummary(data []byte) (FCCBSummary, error) {
	top, err := wire.DecodeRaw(data)
	if err != nil {
		return FCCBSummary{}, fmt.Errorf("fccb: top: %w", err)
	}
	if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
		return FCCBSummary{}, fmt.Errorf("fccb: expected f2 envelope")
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		return FCCBSummary{}, fmt.Errorf("fccb: inner: %w", err)
	}
	var s FCCBSummary
	for _, f := range inner {
		switch {
		case f.Number == 5 && f.Wire == 2:
			s.Path = string(f.Bytes)
		case f.Number == 1 && f.Wire == 2:
			sum := sha256.Sum256(f.Bytes)
			s.F1SHA256 = hex.EncodeToString(sum[:])
			s.F1Size = len(f.Bytes)
			s.extractTypeTree(f.Bytes)
		}
	}
	return s, nil
}

func (s *FCCBSummary) extractTypeTree(data []byte) {
	fields, err := wire.DecodeRaw(data)
	if err != nil { return }
	for _, f := range fields {
		if f.Wire != 2 { continue }
		switch f.Number {
		case 1: // TypeMap (UgcType)
			ut, err := wire.DecodeRaw(f.Bytes)
			if err != nil { continue }
			ts := TypeSummary{}
			for _, u := range ut {
				switch {
				case u.Number == 5 && u.Wire == 2:
					ts.Name = string(u.Bytes)
				case u.Number == 1 && u.Wire == 0:
					ts.Declare = u.Varint
				case u.Number == 2 && (u.Wire == 2 || u.Wire == 0):
					ts.BaseCount++
				case u.Number == 3 && u.Wire == 2:
					ts.Accept = append(ts.Accept, decodePackedU64(u.Bytes)...)
				case u.Number == 3 && u.Wire == 0:
					ts.Accept = append(ts.Accept, u.Varint)
				}
			}
			s.Types = append(s.Types, ts)
		case 2: // CmpProps (TypeProp)
			pf, err := wire.DecodeRaw(f.Bytes)
			if err != nil { continue }
			ps := PropSummary{}
			for _, p := range pf {
				switch {
				case p.Number == 5 && p.Wire == 2:
					ps.Name = string(p.Bytes)
				case p.Number == 2 && p.Wire == 0:
					ps.TypeID = p.Varint
				case p.Number == 4 && p.Wire == 0:
					ps.Attr = p.Varint
				}
			}
			s.Props = append(s.Props, ps)
		case 3: // Components (TypeComp)
			cf, err := wire.DecodeRaw(f.Bytes)
			if err != nil { continue }
			cs := CompSummary{}
			for _, c := range cf {
				if c.Number == 2 && c.Wire == 2 {
					cs.PropCount = len(decodePackedU64(c.Bytes))
				}
			}
			s.Comps = append(s.Comps, cs)
		}
	}
}

func decodePackedU64(b []byte) []uint64 {
	var out []uint64
	for i := 0; i < len(b); {
		var v uint64
		var shift uint
		for i < len(b) {
			x := b[i]
			i++
			v |= uint64(x&0x7f) << shift
			if x&0x80 == 0 { break }
			shift += 7
		}
		out = append(out, v)
	}
	return out
}

func CompareFCCBSummary(a, b FCCBSummary) (equal bool, reasons []string) {
	if a.Path != b.Path {
		reasons = append(reasons, fmt.Sprintf("path: %q != %q", a.Path, b.Path))
	}
	if len(a.Types) != len(b.Types) {
		reasons = append(reasons, fmt.Sprintf("types count: %d != %d", len(a.Types), len(b.Types)))
	}
	n := len(a.Types); if len(b.Types) < n { n = len(b.Types) }
	for i := 0; i < n; i++ {
		if a.Types[i].Name != b.Types[i].Name { reasons = append(reasons, fmt.Sprintf("type[%d].name: %q != %q", i, a.Types[i].Name, b.Types[i].Name)) }
		if a.Types[i].Declare != b.Types[i].Declare { reasons = append(reasons, fmt.Sprintf("type[%d].declare: %d != %d", i, a.Types[i].Declare, b.Types[i].Declare)) }
		if fmt.Sprint(a.Types[i].Accept) != fmt.Sprint(b.Types[i].Accept) { reasons = append(reasons, fmt.Sprintf("type[%d].accept: %v != %v", i, a.Types[i].Accept, b.Types[i].Accept)) }
	}
	if len(a.Props) != len(b.Props) { reasons = append(reasons, fmt.Sprintf("props count: %d != %d", len(a.Props), len(b.Props))) }
	n = len(a.Props); if len(b.Props) < n { n = len(b.Props) }
	for i := 0; i < n; i++ {
		if a.Props[i].Name != b.Props[i].Name { reasons = append(reasons, fmt.Sprintf("prop[%d].name: %q != %q", i, a.Props[i].Name, b.Props[i].Name)) }
		if a.Props[i].TypeID != b.Props[i].TypeID { reasons = append(reasons, fmt.Sprintf("prop[%d].type: %d != %d", i, a.Props[i].TypeID, b.Props[i].TypeID)) }
		if a.Props[i].Attr != b.Props[i].Attr { reasons = append(reasons, fmt.Sprintf("prop[%d].attr: %d != %d", i, a.Props[i].Attr, b.Props[i].Attr)) }
	}
	if len(a.Comps) != len(b.Comps) { reasons = append(reasons, fmt.Sprintf("comps count: %d != %d", len(a.Comps), len(b.Comps))) }
	n = len(a.Comps); if len(b.Comps) < n { n = len(b.Comps) }
	for i := 0; i < n; i++ {
		if a.Comps[i].PropCount != b.Comps[i].PropCount { reasons = append(reasons, fmt.Sprintf("comp[%d].propCount: %d != %d", i, a.Comps[i].PropCount, b.Comps[i].PropCount)) }
	}
	return len(reasons) == 0, reasons
}
