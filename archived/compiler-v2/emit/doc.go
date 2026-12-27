// Package emit encodes a typed ir.Program into stock-shaped OB56 protobuf
// wire bytes. Every opcode, field number and ABI sentinel comes from the
// pinned dialect.Descriptor/Lookup; inherently unstable stock counter IDs are
// never guessed or bridged (DEBT-001, F-REA-007).
package emit
