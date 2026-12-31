package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun_Version(t *testing.T) {
	var out, err bytes.Buffer
	code := run([]string{"-ver"}, &out, &err)
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	if strings.TrimSpace(out.String()) != "1.14.1" {
		t.Fatalf("out=%q", out.String())
	}
}

func TestRun_NoArgs_InputEmpty(t *testing.T) {
	var out, err bytes.Buffer
	code := run(nil, &out, &err)
	if code != 1 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	if !strings.Contains(err.String(), "The input path cannot be empty.") {
		t.Fatalf("err=%q", err.String())
	}
}

func TestRun_Help_PrintsUsageAndInputEmpty(t *testing.T) {
	var out, err bytes.Buffer
	code := run([]string{"-h"}, &out, &err)
	if code != 1 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	s := err.String()
	for _, want := range []string{"Usage of fccompile:", "The input path cannot be empty."} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %q", want, s)
		}
	}
}

func TestRun_UnknownFlag_PrintsUsageAndInputEmpty(t *testing.T) {
	var out, err bytes.Buffer
	code := run([]string{"-nope"}, &out, &err)
	if code != 1 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	s := err.String()
	for _, want := range []string{"flag provided but not defined: -nope", "Usage of fccompile:", "The input path cannot be empty."} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %q", want, s)
		}
	}
}

func TestRun_MissingIValue(t *testing.T) {
	var out, err bytes.Buffer
	code := run([]string{"-i"}, &out, &err)
	if code != 1 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	s := err.String()
	for _, want := range []string{"flag needs an argument: -i", "Usage of fccompile:", "The input path cannot be empty."} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %q", want, s)
		}
	}
}

func TestRun_InvalidPath_StockMessage(t *testing.T) {
	var out, err bytes.Buffer
	code := run([]string{"-i", "C:/definitely/not/exist_9f2c"}, &out, &err)
	if code != 1 {
		t.Fatalf("code=%d err=%q", code, err.String())
	}
	if !strings.Contains(err.String(), "The input path is not a valid path:  C:/definitely/not/exist_9f2c") {
		t.Fatalf("err=%q", err.String())
	}
}

func TestSplitInputs(t *testing.T) {
	got := splitInputs("./A;./B;; ./C ;")
	want := []string{"./A", "./B", "./C"}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got=%v want=%v", got, want)
		}
	}
}
