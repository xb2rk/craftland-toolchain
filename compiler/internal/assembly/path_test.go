package assembly_test

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/toolchain"
)

// TestDisplayPathPinsV1Rule pins the V1 prefix rule exactly:
// "./" + file when already Assets/..., else "./Assets/" + file
// (audit 15.34; V3's unconditional ./Assets prefix is the drift
// this row exists to kill).
func TestDisplayPathPinsV1Rule(t *testing.T) {
	cases := map[string]string{
		"Assets/Main.fcg":      "./Assets/Main.fcg",
		"Main.fcg":             "./Assets/Main.fcg",
		"Assets/Sub/Types.fcc": "./Assets/Sub/Types.fcc",
		"project/Assets/A.fcg": "./Assets/project/Assets/A.fcg",
		"./Assets/Main.fcg":    "./Assets/./Assets/Main.fcg",
	}
	for in, want := range cases {
		if got := assembly.DisplayPath(in); got != want {
			t.Errorf("DisplayPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSourceKeyFromDisplayInvertsDisplay pins the V1
// SourceKeyFromDisplay inverse (emit/files.go): strip ./ then
// a single Assets/ prefix.
func TestSourceKeyFromDisplayInvertsDisplay(t *testing.T) {
	cases := map[string]string{
		"./Assets/Main.fcg":      "Main.fcg",
		"./Assets/Sub/Types.fcc": "Sub/Types.fcc",
		"Main.fcg":               "Main.fcg",
		`.\Assets\Main.fcg`:      "Main.fcg",
	}
	for in, want := range cases {
		if got := assembly.SourceKeyFromDisplay(in); got != want {
			t.Errorf("SourceKeyFromDisplay(%q) = %q, want %q", in, got, want)
		}
	}
	if got := assembly.SourceKeyFromDisplay(assembly.DisplayPath("Assets/Main.fcg")); got != "Main.fcg" {
		t.Errorf("round-trip = %q, want Main.fcg", got)
	}
}

// TestBlobIDRoundTrip pins the editor BlobID formula
// base64(prefix || displayPath) and its inverse, plus the
// fail-closed validation of V1 loader/editor.go BlobID.
func TestBlobIDRoundTrip(t *testing.T) {
	id, err := assembly.BlobID([]byte("ABC"), "Assets/Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	if got := assembly.BlobSourcePath(id); got != "./Assets/Main.fcg" {
		t.Errorf("BlobSourcePath(%q) = %q, want ./Assets/Main.fcg", id, got)
	}
	// The .fccb suffix form decodes identically (bundle names).
	if got := assembly.BlobSourcePath(id + ".fccb"); got != "./Assets/Main.fcg" {
		t.Errorf("BlobSourcePath(.fccb) = %q", got)
	}
	for _, bad := range []string{"../escape.fcg", `Assets\Main.fcg`, ".", "/abs.fcg"} {
		if _, err := assembly.BlobID([]byte("ABC"), bad); err == nil {
			t.Errorf("BlobID(%q) must fail closed", bad)
		}
	}
}

// TestBlobIDStockVector pins the stock-observed S002 blob name
// (V3 manifest_test golden) byte-exactly in both directions:
// BlobID(prefix, source) reproduces the stock name, and
// BlobSourcePath recovers the display path from it.
func TestBlobIDStockVector(t *testing.T) {
	const stockID = "u61z4Fw9Li9Bc3NldHMvR3JhcGguZmNn"
	if got := assembly.BlobSourcePath(stockID); got != "./Assets/Graph.fcg" {
		t.Errorf("BlobSourcePath(stock) = %q, want ./Assets/Graph.fcg", got)
	}
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	got, err := assembly.BlobID(prefix, "Assets/Graph.fcg")
	if err != nil {
		t.Fatal(err)
	}
	if got != stockID {
		t.Errorf("BlobID(stock prefix) = %q, want %q", got, stockID)
	}
	if got := assembly.BlobSourcePath("!!!not-base64!!!"); got != "" {
		t.Errorf("BlobSourcePath(garbage) = %q, want empty", got)
	}
	if got := assembly.BlobSourcePath(""); got != "" {
		t.Errorf("BlobSourcePath(empty) = %q, want empty", got)
	}
}

// TestGraphIDEditorAndSynthetic pins both graph-ID forms: the
// editor BlobID when a snapshot exists, else the synthetic
// own:// registration ID (V1 bind/graph.go CandidateGraphID).
func TestGraphIDEditorAndSynthetic(t *testing.T) {
	ed := &toolchain.EditorSnapshot{Prefix: []byte("ABC")}
	blob, err := assembly.BlobID([]byte("ABC"), "Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	got, err := assembly.GraphID(ed, "Main.fcg")
	if err != nil || got != blob {
		t.Errorf("GraphID(editor) = %q,%v want %q", got, err, blob)
	}
	got, err = assembly.GraphID(nil, "Main.fcg")
	if err != nil || got != "own://./Assets/Main.fcg" {
		t.Errorf("GraphID(nil) = %q,%v want own://./Assets/Main.fcg", got, err)
	}
	if _, err := assembly.EditorBlobID(nil, "Main.fcg"); err == nil {
		t.Errorf("EditorBlobID(nil editor) must fail closed")
	}
	fn := assembly.GraphIDFunc(ed)
	if fn("Main.fcg") != blob {
		t.Errorf("GraphIDFunc(editor)(Main.fcg) = %q, want %q", fn("Main.fcg"), blob)
	}
	if assembly.DisplayPathFunc()("Assets/Main.fcg") != "./Assets/Main.fcg" {
		t.Errorf("DisplayPathFunc mismatch")
	}
	// GraphID against an unrepresentable path fails closed in
	// editor mode but the synthetic form stays total.
	if _, err := assembly.GraphID(ed, "../x.fcg"); err == nil {
		t.Errorf("GraphID(editor, ../x.fcg) must fail closed")
	}
}
