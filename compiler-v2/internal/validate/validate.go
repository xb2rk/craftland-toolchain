package validate

import (
	"fmt"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
)

// ValidateGraphBytes decodes and checks a real OB56 graph blob.
// Independent of emitter internals: it decodes bytes via compwire schema.
func ValidateGraphBytes(artifact []byte, schema compwire.Schema) diag.Diagnostics {
	if schema == nil {
		schema = compwire.StockOB56Schema()
	}
	inner := compwire.UnwrapBlob(artifact)
	msg, err := compwire.Decode(inner, "Graph", schema)
	if err != nil {
		return diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: decode graph: " + err.Error()}}
	}
	var diags diag.Diagnostics
	if msg.GetStr(5) == "" {
		diags = append(diags, diag.Diagnostic{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: graph name is empty"})
	}
	if msg.GetStr(1) == "" {
		diags = append(diags, diag.Diagnostic{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: graph id is empty"})
	}
	// Basic structural sanity for vars/funcs (field numbers from schema data).
	for i, v := range msg.GetMsgs(3) {
		if v.GetStr(2) == "" {
			diags = append(diags, diag.Diagnostic{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: fmt.Sprintf("validate: var[%d] name is empty", i)})
		}
	}
	for i, f := range msg.GetMsgs(4) {
		if f.GetStr(2) == "" {
			diags = append(diags, diag.Diagnostic{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: fmt.Sprintf("validate: func[%d] name is empty", i)})
		}
	}
	_ = inner
	return diags
}
