package validate

import (
	"fmt"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/wire"
)

// ValidateGraphBytes decodes a wrapped graph blob and checks structural
// invariants using only the pinned descriptor and raw TLV decode.
func ValidateGraphBytes(data []byte, lookup *dialect.Lookup) []contract.Diagnostic {
	c := &diag.Collector{}
	if lookup == nil {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: "validate: nil dialect lookup",
		})
		return c.Sorted()
	}
	abi := lookup.ABI()
	inner, err := wire.UnwrapBlob(data, abi.GraphEnvelopeNo)
	if err != nil {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: "validate: envelope: " + err.Error(),
		})
		return c.Sorted()
	}
	fields, err := wire.Decode(inner)
	if err != nil {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: "validate: graph: " + err.Error(),
		})
		return c.Sorted()
	}
	checkFields(c, "Graph", fields, lookup)
	seenID, seenName := false, false
	for _, f := range fields {
		spec, ok := lookup.WireField("Graph", uint32(f.No))
		if !ok {
			continue
		}
		switch spec.Name {
		case "ID":
			seenID = f.Wire == wire.WireLen && len(f.Bytes) > 0
		case "Name":
			seenName = f.Wire == wire.WireLen && len(f.Bytes) > 0
		case "Variables", "Functions":
			sub, derr := wire.Decode(f.Bytes)
			if derr != nil {
				_ = c.Add(contract.Diagnostic{
					Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
					Phase: contract.PhaseValidate, Message: fmt.Sprintf("validate: Graph.%s: %v", spec.Name, derr),
				})
				continue
			}
			checkSubNames(c, spec.Name, sub, lookup)
		}
	}
	if !seenID {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: "validate: graph ID missing or empty",
		})
	}
	if !seenName {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: "validate: graph name missing or empty",
		})
	}
	return c.Sorted()
}

func checkFields(c *diag.Collector, schema string, fields []wire.RawField, lookup *dialect.Lookup) {
	for _, f := range fields {
		spec, ok := lookup.WireField(schema, uint32(f.No))
		if !ok {
			_ = c.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseValidate, Message: fmt.Sprintf("validate: unknown field %s.%d", schema, f.No),
			})
			continue
		}
		want := wire.WireVarint
		switch spec.Kind {
		case "string", "message", "packed":
			want = wire.WireLen
		case "fixed32":
			want = wire.WireFixed32
		}
		if f.Wire != want {
			_ = c.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase:   contract.PhaseValidate,
				Message: fmt.Sprintf("validate: %s.%d wire type %d, want %d", schema, f.No, f.Wire, want),
			})
		}
		if spec.Kind == "fixed32" && len(f.Bytes) != 4 {
			_ = c.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseValidate, Message: fmt.Sprintf("validate: %s.%d f32 length %d, want 4", schema, f.No, len(f.Bytes)),
			})
		}
	}
}

func checkSubNames(c *diag.Collector, parent string, sub []wire.RawField, lookup *dialect.Lookup) {
	schema := "VarDef"
	if parent == "Functions" {
		schema = "FuncCaller"
	}
	var no contract.FieldNo
	for _, spec := range lookup.WireFields(schema) {
		if spec.Name == "Name" {
			no = contract.FieldNo(spec.No)
		}
	}
	checkFields(c, schema, sub, lookup)
	found := false
	for _, s := range sub {
		if s.No == no && s.Wire == wire.WireLen && len(s.Bytes) > 0 {
			found = true
		}
	}
	if !found {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: fmt.Sprintf("validate: %s name missing", schema),
		})
	}
}
