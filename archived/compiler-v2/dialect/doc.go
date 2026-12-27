// Package dialect owns the hash-pinned data description of one compiler
// generation. Knowledge that belongs to a stock version (opcodes, carrier
// pins, wire schemas, roles, capabilities, implicit enum values) lives in
// embedded data, never in scattered Go constants. Adding a generation means
// adding data + fixtures, not editing algorithms.
package dialect
