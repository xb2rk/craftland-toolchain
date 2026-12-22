package studiowrap

import (
	"strconv"
	"strings"
)

type flagSpec struct {
	takesValue bool
	boolFlag   bool
	delegate   bool
}

// flagSpecs mirrors the Studio compiler CLI surface. Only canonical
// preview flags are routed to the emitter; help/version/agent/release or
// unknown flags delegate untouched to the stock compiler.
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
	"-elog":     {boolFlag: true, delegate: true},
}

type invocation struct {
	args           []string
	values         map[string]string
	has            map[string]bool
	delegateReason string
	devWorkers     int
	devCache       string
}

func parseInvocation(args []string) invocation {
	cleaned, devWorkers, devCache := extractDevFlags(args)
	args = cleaned
	inv := invocation{
		args:       append([]string(nil), args...),
		values:     map[string]string{},
		has:        map[string]bool{},
		devWorkers: devWorkers,
		devCache:   devCache,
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
		return inv
	}
	return inv
}

// extractDevFlags pulls the unified binary's dev-only performance
// flags (-workers/--workers and -cache/--cache/-parseCache, either
// "-flag value" or "-flag=value") out of a Studio invocation so a
// human running the slot binary manually can tune them without
// breaking argv delegation to stock. All other tokens pass through
// untouched (including other dev-only flags, which then delegate as
// unknown flags exactly as before).
func extractDevFlags(args []string) (cleaned []string, workers int, cache string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasVal := a, "", false
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			key, val, hasVal = a[:eq], a[eq+1:], true
		}
		switch key {
		case "-workers", "--workers":
			if !hasVal && i+1 < len(args) {
				i++
				val = args[i]
				hasVal = true
			}
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				workers = n
			}
		case "-cache", "--cache", "-parseCache", "--parseCache":
			if !hasVal && i+1 < len(args) {
				i++
				val = args[i]
				hasVal = true
			}
			if hasVal {
				cache = val
			}
		default:
			cleaned = append(cleaned, a)
		}
	}
	return cleaned, workers, cache
}
