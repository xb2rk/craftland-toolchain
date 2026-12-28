package validate

import (
	"fmt"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/wire"
)

// Result holds validation diagnostics.
type Result struct {
	Diagnostics []contract.Diagnostic
}

// ValidateGraph performs basic structural validation (P7 slice).
func ValidateGraph(g *wire.Msg) Result {
	var diags []contract.Diagnostic
	if g == nil {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleValidateInvalid, Severity: contract.SeverityError, Phase: contract.PhaseValidate, Message: "nil graph"})
		return Result{Diagnostics: diags}
	}
	name := wire.MsgStr(g, wire.GraphFieldName)
	if name == "" {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleValidateInvalid, Severity: contract.SeverityError, Phase: contract.PhaseValidate, Message: fmt.Sprintf("graph missing name")})
	}
	diags = append(diags, nilEntries(g, wire.GraphFieldName)...)
	return Result{Diagnostics: diags}
}

// nilEntries reports typed-nil *Msg values nested anywhere in the graph
// message tree. Emit drops unsupported subtrees instead of inserting nil,
// so a nil here means a producer bug; encoding would otherwise have to
// guess. Depth is bounded by the message tree emit constructs (no cycles:
// wire messages are trees built bottom-up).
func nilEntries(m *wire.Msg, field int) []contract.Diagnostic {
	var diags []contract.Diagnostic
	for num, vals := range m.V {
		for _, v := range vals {
			sub, ok := v.(*wire.Msg)
			if !ok {
				continue
			}
			if sub == nil {
				diags = append(diags, contract.Diagnostic{Rule: contract.RuleValidateInvalid, Severity: contract.SeverityError, Phase: contract.PhaseValidate, Message: fmt.Sprintf("nil submessage at field %d (under field %d)", num, field)})
				continue
			}
			diags = append(diags, nilEntries(sub, num)...)
		}
	}
	return diags
}
