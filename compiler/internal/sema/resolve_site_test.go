package sema

import "testing"

// TestPreludeEligible pins the prelude table: the single
// deny cell is builtin enums looked up from project
// modules; everything else with the prelude enabled allows.
func TestPreludeEligible(t *testing.T) {
	reg := Build(nil, nil, nil, nil)
	cases := []struct {
		from, origin Origin
		kind         Kind
		want         bool
	}{
		{OriginProject, OriginBuiltin, KindEnum, false},
		{OriginProject, OriginBuiltin, KindType, true},
		{OriginProject, OriginBuiltin, KindComponent, true},
		{OriginProject, OriginBuiltin, KindAlias, true},
		{OriginProject, OriginEditor, KindEnum, true},
		{OriginProject, OriginProject, KindEnum, true},
		{OriginBuiltin, OriginBuiltin, KindEnum, true},
		{OriginEditor, OriginBuiltin, KindEnum, true},
		{OriginEditor, OriginEditor, KindEnum, true},
	}
	for _, tc := range cases {
		if got := reg.PreludeEligible(tc.from, tc.origin, tc.kind); got != tc.want {
			t.Errorf("PreludeEligible(from=%v origin=%v kind=%v) = %v, want %v", tc.from, tc.origin, tc.kind, got, tc.want)
		}
	}
}
