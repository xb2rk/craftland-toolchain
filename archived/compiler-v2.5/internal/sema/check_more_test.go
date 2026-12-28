package sema

import (
	"testing"

	"craftland/compiler-v2.5/internal/contract"
)

func TestCheckMoreAccepts(t *testing.T) {
	cases := map[string]string{
		"typeof":          "graph Main {\n  func F() {\n    var t Type = typeof(int)\n  }\n}\n",
		"list_literal":    "graph Main {\n  func F() {\n    var xs List<int> = List<int>{1, 2}\n  }\n}\n",
		"map_literal":     "graph Main {\n  func F() {\n    var m Map<string, int> = Map<string, int>{\"a\": 1}\n  }\n}\n",
		"empty_map_typed": "graph Main {\n  func F() {\n    var m Map<string, int> = {}\n  }\n}\n",
		"while_loop":      "graph Main {\n  func F() {\n    var i int = 0\n    while i < 10 {\n      i = i + 1\n    }\n  }\n}\n",
		"if_else":         "graph Main {\n  func F(a int) int {\n    if a > 0 {\n      return a\n    } else {\n      return 0\n    }\n  }\n}\n",
		"string_concat":   "graph Main {\n  func F() string {\n    return \"a\" + 1\n  }\n}\n",
		"bool_logic":      "graph Main {\n  func F(a bool, b bool) bool {\n    return a && b || !a\n  }\n}\n",
		"bitwise":         "graph Main {\n  func F(a int, b int) int {\n    return a & b | a ^ b\n  }\n}\n",
		"compound_assign": "graph Main {\n  func F() {\n    var i int = 0\n    i += 1\n  }\n}\n",
		"paren_expr":      "graph Main {\n  func F() int {\n    return (1 + 2) * 3\n  }\n}\n",
		"compare_ints":    "graph Main {\n  func F(a int, b int) bool {\n    return a <= b\n  }\n}\n",
		"return_void":     "graph Main {\n  func F() {\n    return\n  }\n}\n",
	}
	for name, mainSrc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkProject(t, checkLib, mainSrc)
			if len(diags) != 0 {
				t.Fatalf("diags: %+v", diags)
			}
		})
	}
}

func TestCheckMoreRejects2(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want contract.RuleID
	}{
		{"bad_cast_unknown", "graph Main {\n  func F() {\n    var x object = 1\n    var y Nope = (Nope)x\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"bad_return_in_void", "graph Main {\n  func F() {\n    return 1\n  }\n}\n", contract.RuleSemaReturnMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := checkProject(t, checkLib, tc.src)
			if rules(diags)[tc.want] == 0 {
				t.Fatalf("want rule %s, got %+v", tc.want, diags)
			}
		})
	}
}
