package toolchain

import (
	"strings"
	"testing"

	"craftland/compiler-v3/internal/dialect"
)

func pinTestMirror(t *testing.T) *Mirror {
	t.Helper()
	m, err := ParseMirror([]byte(mirrorFixture))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestValidatePinsAcceptsOB56(t *testing.T) {
	if err := ValidatePins(dialect.OB56Descriptor(), pinTestMirror(t)); err != nil {
		t.Fatalf("OB56 descriptor + fixture mirror must validate: %v", err)
	}
}

func TestValidatePinsRejectsNilDescriptor(t *testing.T) {
	err := ValidatePins(nil, pinTestMirror(t))
	if err == nil || !strings.Contains(err.Error(), "nil descriptor") {
		t.Fatalf("nil descriptor must fail closed, got %v", err)
	}
}

func TestValidatePinsRejectsOpcodeDrift(t *testing.T) {
	d := dialect.OB56Descriptor()
	for i := range d.Opcodes {
		if d.Opcodes[i].Name == dialect.OpDefLocalVar {
			d.Opcodes[i].Code = 9999
		}
	}
	err := ValidatePins(d, pinTestMirror(t))
	if err == nil || !strings.Contains(err.Error(), "DefLocalVar") {
		t.Fatalf("renumbered opcode must fail, got %v", err)
	}
}

func TestValidatePinsRejectsMissingOpcode(t *testing.T) {
	d := dialect.OB56Descriptor()
	d.Opcodes = d.Opcodes[:len(d.Opcodes)-1]
	// Ensure a required opcode is the one removed.
	found := false
	for _, op := range d.Opcodes {
		if op.Name == dialect.OpGlobalEntity {
			found = true
		}
	}
	if found {
		t.Skip("last opcode is not GlobalEntity; adjust fixture")
	}
	err := ValidatePins(d, pinTestMirror(t))
	if err == nil {
		t.Fatal("missing required opcode must fail")
	}
}

func TestValidatePinsRejectsScalarDrift(t *testing.T) {
	m := pinTestMirror(t)
	m.TypesByName["int"] = 999
	err := ValidatePins(dialect.OB56Descriptor(), m)
	if err == nil || !strings.Contains(err.Error(), "int") {
		t.Fatalf("drifted scalar pin must fail, got %v", err)
	}
}
