package studiowrap

import "strings"

type flagSpec struct {
	takesValue bool
	boolFlag   bool
	delegate   bool
}

// flagSpecs mirrors the Studio compiler CLI surface: only
// the canonical preview flags are
// routed to our compiler; help/version/agent/session and every
// unknown flag delegate untouched to stock.
var flagSpecs = map[string]flagSpec{
	"-i":        {takesValue: true},
	"-o":        {takesValue: true},
	"-e":        {takesValue: true},
	"-s":        {takesValue: true},
	"-bnd":      {takesValue: true},
	"-g":        {boolFlag: true},
	"-d":        {boolFlag: true},
	"-c":        {boolFlag: true, delegate: true},
	"-k":        {boolFlag: true, delegate: true},
	"-m":        {boolFlag: true, delegate: true},
	"-beta":     {boolFlag: true, delegate: true},
	"-h":        {boolFlag: true, delegate: true},
	"--help":    {boolFlag: true, delegate: true},
	"-help":     {boolFlag: true, delegate: true},
	"-ver":      {boolFlag: true, delegate: true},
	"-version":  {boolFlag: true, delegate: true},
	"--version": {boolFlag: true, delegate: true},
	"-agent":    {takesValue: true, delegate: true},
	"-session":  {takesValue: true, delegate: true},
	"-elogjson": {boolFlag: true, delegate: true}, // stock telemetry flag (REA-verified name)
}

type invocation struct {
	args           []string
	values         map[string]string
	has            map[string]bool
	delegateReason string
}

// parseInvocation classifies a stock argv. Anything our
// compiler does not fully understand delegates to stock with a
// machine-readable reason (never guess at unknown surface).
func parseInvocation(args []string) invocation {
	inv := invocation{
		args:   append([]string(nil), args...),
		values: map[string]string{},
		has:    map[string]bool{},
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		spec, known := flagSpecs[arg]
		if known && spec.delegate {
			inv.delegateReason = "delegate-token:" + arg
			return inv
		}
		if known && spec.takesValue {
			if i+1 >= len(args) {
				inv.delegateReason = "missing-value:" + arg
				return inv
			}
			inv.values[arg] = args[i+1]
			inv.has[arg] = true
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if known && spec.boolFlag {
				inv.has[arg] = true
				continue
			}
			inv.delegateReason = "unknown-flag:" + arg
			return inv
		}
		inv.delegateReason = "positional:" + arg
		return inv
	}
	for _, required := range []string{"-i", "-o", "-e", "-s"} {
		if inv.values[required] == "" {
			inv.delegateReason = "missing-required:" + required
			return inv
		}
	}
	if strings.Contains(inv.values["-i"], ";") {
		inv.delegateReason = "unsupported-multiple-inputs"
	}
	return inv
}
