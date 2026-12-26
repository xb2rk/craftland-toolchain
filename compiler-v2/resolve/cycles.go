package resolve

import (
	"fmt"
	"sort"
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
)

// CheckImportCycles detects self-imports and cycles in the resolved import
// graph. DFS starts from sorted paths so diagnostics are deterministic and
// independent of caller order; every cycle reports one typed diagnostic.
func CheckImportCycles(units []ResolvedUnit) []contract.Diagnostic {
	edges := make(map[string][]ImportRef, len(units))
	for _, u := range units {
		from := normPath(u.File.Path)
		for _, imp := range u.Imports {
			target := normPath(imp.TargetFile)
			if target == from {
				edges[from] = append(edges[from], imp)
				continue
			}
			edges[from] = append(edges[from], imp)
		}
	}
	for from := range edges {
		sort.Slice(edges[from], func(i, j int) bool {
			return normPath(edges[from][i].TargetFile) < normPath(edges[from][j].TargetFile)
		})
	}
	collector := &diag.Collector{}
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	state := make(map[string]uint8)
	var stack []string
	reported := map[string]bool{}
	keys := make([]string, 0, len(edges))
	for k := range edges {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var visit func(string)
	visit = func(node string) {
		state[node] = visiting
		stack = append(stack, node)
		for _, imp := range edges[node] {
			target := normPath(imp.TargetFile)
			switch state[target] {
			case visiting:
				start := -1
				for i, p := range stack {
					if p == target {
						start = i
						break
					}
				}
				cycle := append(append([]string(nil), stack[start:]...), target)
				key := strings.Join(cycle, "->")
				if reported[key] {
					continue
				}
				reported[key] = true
				_ = collector.Add(contract.Diagnostic{
					Code: contract.DiagImportCycle, Severity: contract.SeverityError,
					Phase: contract.PhaseResolve, Span: imp.Span,
					Message: fmt.Sprintf("import cycle: %s", key),
				})
			case unvisited:
				if _, exists := edges[target]; exists {
					visit(target)
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[node] = done
	}
	for _, k := range keys {
		if state[k] == unvisited {
			visit(k)
		}
	}
	return collector.Sorted()
}
