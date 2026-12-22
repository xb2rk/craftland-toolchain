package studiowrap

import "testing"

func canonicalArgs(extra ...string) []string {
	args := []string{
		"-i", "Assets",
		"-o", "Temp/UGCLanguage/compiled",
		"-e", "Temp/UGCLanguage/editorGen",
		"-s", "Temp/UGCLanguage/editorGen/EditorGenSymbol.json",
		"-g", "-bnd", "-----------boundary-----------",
	}
	return append(args, extra...)
}

func TestParseInvocationCanonicalPreview(t *testing.T) {
	args := canonicalArgs("-d")
	inv := parseInvocation(args)
	if inv.delegateReason != "" {
		t.Fatalf("canonical preview delegated: %q", inv.delegateReason)
	}
	if inv.values["-i"] != "Assets" || inv.values["-o"] != "Temp/UGCLanguage/compiled" {
		t.Fatalf("values = %+v", inv.values)
	}
	if inv.values["-e"] != "Temp/UGCLanguage/editorGen" || inv.values["-s"] != "Temp/UGCLanguage/editorGen/EditorGenSymbol.json" {
		t.Fatalf("editorGen args = %+v", inv.values)
	}
	if inv.values["-bnd"] != "-----------boundary-----------" || !inv.has["-g"] || !inv.has["-d"] {
		t.Fatalf("flags = %+v", inv.has)
	}
}

func TestParseInvocationDelegatesUnsupportedSurface(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"help", []string{"-h"}, "delegate-token:-h"},
		{"version", []string{"-ver"}, "delegate-token:-ver"},
		{"release", canonicalArgs("-c"), "delegate-token:-c"},
		{"keep", canonicalArgs("-k"), "delegate-token:-k"},
		{"map", canonicalArgs("-m"), "delegate-token:-m"},
		{"beta", canonicalArgs("-beta"), "delegate-token:-beta"},
		{"agent", append(canonicalArgs(), "-agent", "x"), "delegate-token:-agent"},
		{"session", append(canonicalArgs(), "-session", "x"), "delegate-token:-session"},
		{"elog", append(canonicalArgs(), "-elog"), "delegate-token:-elog"},
		{"unknown", canonicalArgs("-x"), "unknown-flag:-x"},
		{"equals form", []string{"-i=Assets"}, "unknown-flag:-i=Assets"},
		{"positional", canonicalArgs("extra"), "positional:extra"},
		{"missing value", []string{"-i"}, "missing-value:-i"},
		{"missing required", []string{"-i", "Assets", "-o", "out"}, "missing-required:-e"},
		{"multiple inputs", []string{"-i", "Assets;Tools", "-o", "o", "-e", "e", "-s", "s"}, "unsupported-multiple-inputs"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := parseInvocation(tc.args)
			if inv.delegateReason != tc.want {
				t.Fatalf("delegateReason = %q, want %q", inv.delegateReason, tc.want)
			}
			if len(inv.args) != len(tc.args) {
				t.Fatalf("args mutated: %v", inv.args)
			}
			for i := range tc.args {
				if inv.args[i] != tc.args[i] {
					t.Fatalf("arg %d changed: %q -> %q", i, tc.args[i], inv.args[i])
				}
			}
		})
	}
}
