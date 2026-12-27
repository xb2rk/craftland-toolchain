// Package wire implements deterministic protobuf TLV encoding/decoding over
// typed contract.FieldValue. It never uses map[string][]any and fails closed on
// unsupported wire types or truncated input.
package wire
