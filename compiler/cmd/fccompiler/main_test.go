package main

import "testing"

func TestIsSlotInvocation(t *testing.T) {
	cases := []struct {
		argv0 string
		args  []string
		want  bool
	}{
		{"fccompile_external.exe", nil, true},
		{"fccompile_external_OB56.exe", []string{"-ver"}, true},
		{`C:\Studio\fccompile_external.exe`, []string{"--workers", "2"}, true},
		{"fccompile.exe", nil, true},
		{"fccompiler.exe", nil, false},
		{"fccompiler", []string{"--version"}, false},
		{"fccompiler.exe", []string{"-i", "Assets", "-o", "out"}, true},
		{"fccompiler.exe", []string{"-i=Assets"}, true},
		{"fccompiler.exe", []string{"-bnd=---"}, true},
		{"fccompiler.exe", []string{"--assets", "x"}, false},
		{"fccompiler.exe", []string{"--", "-i"}, false},
		{"fccompiler.exe", []string{"-h"}, false},
		{"fccompile_external.exe", []string{"--assets", "x"}, false},
		{"fccompile.exe", []string{"-compiler", "x"}, false},
		{"fccompile_external.exe", []string{"-ver"}, true},
	}
	for _, tc := range cases {
		if got := isSlotInvocation(tc.argv0, tc.args); got != tc.want {
			t.Fatalf("isSlotInvocation(%q, %v) = %v, want %v", tc.argv0, tc.args, got, tc.want)
		}
	}
}
