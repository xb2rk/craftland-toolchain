package validate

import (
	"encoding/json"
	"fmt"

	"craftland/compiler-v3/internal/assembly"
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/wire"
)

type Result struct {
	Diagnostics []contract.Diagnostic
}

func (r Result) OK() bool {
	for _, d := range r.Diagnostics {
		if d.Severity == contract.SeverityError {
			return false
		}
	}
	return true
}

func errf(msg string) contract.Diagnostic {
	return contract.Diagnostic{Severity: contract.SeverityError, Phase: contract.PhaseValidate, Rule: contract.RuleValidateInvalid, Message: msg}
}

func Bundle(b assembly.Bundle) Result {
	var diags []contract.Diagnostic
	man, ok := b.Files[assembly.ManifestName]
	if !ok {
		diags = append(diags, errf("validate: missing "+assembly.ManifestName))
		return Result{Diagnostics: diags}
	}
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		diags = append(diags, errf("validate: manifest json: "+err.Error()))
		return Result{Diagnostics: diags}
	}
	if m.ScriptDepend == nil || m.GraphID2Path == nil || m.ForceExportScripts == nil || m.ElementEnumValueIDs == nil {
		diags = append(diags, errf("validate: manifest missing required object field"))
	}
	for graphID, dp := range m.GraphID2Path {
		blob, ok := b.Files[graphID]
		if !ok {
			diags = append(diags, errf("validate: missing graph blob for "+dp))
			continue
		}
		inner := wire.UnwrapBlob(blob)
		if len(inner) == 0 {
			diags = append(diags, errf("validate: empty/invalid blob for "+dp))
			continue
		}
		msg := wire.DecodeMsg(inner, "Graph")
		if msg == nil {
			diags = append(diags, errf("validate: graph decode failed for "+dp))
			continue
		}
		if wire.MsgStr(msg, wire.GraphFieldName) == "" {
			diags = append(diags, errf(fmt.Sprintf("validate: graph %s missing name", dp)))
		}
	}
	_ = man
	return Result{Diagnostics: diags}
}
