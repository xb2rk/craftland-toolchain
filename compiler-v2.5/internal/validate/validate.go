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
	return Result{Diagnostics: diags}
}
