package contract

import (
	_ "embed"
	"encoding/json"
)

// RuleID identifies one diagnostic rule. Stock rules (1..RuleCatalogCount)
// mirror the pinned catalog in diag_catalog.json (generated from
// lab/oracle/catalog.json); internal rules (>= 1000) cover conditions with no
// stock equivalent (wire/proof failures) instead of impersonating a stock code.
type RuleID uint16

// RuleUnknown is the zero/missing rule; diagnostics carrying it are rejected
// by the collector unless explicitly constructed for tests.
const RuleUnknown RuleID = 0

// Internal rules (no stock equivalent).
const (
	RuleInternalWireSchema RuleID = 1001
	RuleInternalProof      RuleID = 1002
)

// RuleInfo is the immutable description of one diagnostic rule.
type RuleInfo struct {
	Code     string // stock code (e.g. "Error_AssignmentTypeNotMatch"); empty for internal rules
	Name     string // stable symbolic name for internal rules / display
	Template string
	Severity Severity
	Phase    Phase
}

//go:embed diag_catalog.json
var diagCatalogJSON []byte

type catalogEntry struct {
	Code     string `json:"code"`
	Template string `json:"template"`
	Severity string `json:"severity"`
	Phase    string `json:"phase"`
}

var (
	ruleByID   map[RuleID]RuleInfo
	ruleByCode map[string]RuleID
)

func parseRulePhase(s string) Phase {
	switch s {
	case "source":
		return PhaseSource
	case "parse":
		return PhaseParse
	case "resolve":
		return PhaseResolve
	case "bind":
		return PhaseBind
	case "alloc":
		return PhaseAlloc
	case "emit":
		return PhaseEmit
	case "validate":
		return PhaseValidate
	default:
		return PhaseBind
	}
}

func parseRuleSeverity(s string) Severity {
	if s == "warning" {
		return SeverityWarning
	}
	return SeverityError
}

func init() {
	ruleByID = map[RuleID]RuleInfo{}
	ruleByCode = map[string]RuleID{}
	var entries []catalogEntry
	if err := json.Unmarshal(diagCatalogJSON, &entries); err != nil {
		panic("contract: embedded diag catalog is invalid: " + err.Error())
	}
	if len(entries) != RuleCatalogCount {
		panic("contract: embedded diag catalog count drift (regenerate via lab/oracle/gen_contract_rules.py)")
	}
	for i, e := range entries {
		id := RuleID(i + 1)
		ruleByID[id] = RuleInfo{Code: e.Code, Template: e.Template,
			Severity: parseRuleSeverity(e.Severity), Phase: parseRulePhase(e.Phase)}
		ruleByCode[e.Code] = id
	}
	ruleByID[RuleUnknown] = RuleInfo{Name: "unknown", Template: "unknown diagnostic: %v", Severity: SeverityError, Phase: PhaseBind}
	ruleByID[RuleInternalWireSchema] = RuleInfo{Name: "internal/wire-schema", Template: "wire schema violation: %v", Severity: SeverityError, Phase: PhaseValidate}
	ruleByID[RuleInternalProof] = RuleInfo{Name: "internal/proof", Template: "proof verification failed: %v", Severity: SeverityError, Phase: PhaseValidate}
}

// Info returns the immutable description of a rule.
func (r RuleID) Info() (RuleInfo, bool) {
	info, ok := ruleByID[r]
	return info, ok
}

// IsKnown reports whether the rule belongs to the closed registry.
func (r RuleID) IsKnown() bool {
	_, ok := ruleByID[r]
	return ok && r != RuleUnknown
}

// String renders the stock code for catalog rules, or the internal name.
func (r RuleID) String() string {
	info, ok := ruleByID[r]
	if !ok {
		return "unknown"
	}
	if info.Code != "" {
		return info.Code
	}
	return info.Name
}

// StockCode returns the stock diagnostic code, or "" for internal rules.
func (r RuleID) StockCode() string {
	info, ok := ruleByID[r]
	if !ok {
		return ""
	}
	return info.Code
}

// RuleByCode resolves a stock diagnostic code to its RuleID.
func RuleByCode(code string) (RuleID, bool) {
	id, ok := ruleByCode[code]
	return id, ok
}
