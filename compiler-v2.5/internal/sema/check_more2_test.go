package sema

import (
	"testing"

	"craftland/compiler-v2.5/internal/contract"
)

func TestCheckCollectionsAndControlFlow(t *testing.T) {
	accepts := map[string]string{
		"switch_stmt": "graph Main {\n  func F(a int) int {\n    switch a {\n    case 1:\n      return 1\n    default:\n      return 0\n    }\n  }\n}\n",
		"list_index":  "graph Main {\n  func F(xs List<int>) int {\n    return xs[0]\n  }\n}\n",
		"map_index":   "graph Main {\n  func F(m Map<string, int>) int {\n    return m[\"a\"]\n  }\n}\n",
		"nested_list": "graph Main {\n  func F() {\n    var xs List<List<int>> = List<List<int>>{List<int>{1}}\n  }\n}\n",
		"for_range":   "graph Main {\n  func F() {\n    for i = 0, 3 {\n      var x int = i\n    }\n  }\n}\n",
	}
	for name, mainSrc := range accepts {
		t.Run(name, func(t *testing.T) {
			diags := checkProject(t, checkLib, mainSrc)
			if len(diags) != 0 {
				t.Fatalf("diags: %+v", diags)
			}
		})
	}

	rejects := []struct {
		name string
		src  string
		want contract.RuleID
	}{
		{"list_elem_mismatch", "graph Main {\n  func F() {\n    var xs List<int> = List<int>{\"a\"}\n  }\n}\n", contract.RuleSemaTypeMismatch},
		{"map_value_mismatch", "graph Main {\n  func F() {\n    var m Map<string, int> = Map<string, int>{\"a\": \"b\"}\n  }\n}\n", contract.RuleSemaTypeMismatch},
	}
	for _, tc := range rejects {
		t.Run(tc.name, func(t *testing.T) {
			diags := checkProject(t, checkLib, tc.src)
			if rules(diags)[tc.want] == 0 {
				t.Fatalf("want rule %s, got %+v", tc.want, diags)
			}
		})
	}
}
