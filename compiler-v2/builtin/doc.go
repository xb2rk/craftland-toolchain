// Package builtin parses the pinned BuiltinSymbol.json mirror into an
// immutable typed index of symbol/type/enum/API/event IDs. All IDs consumed by
// bind and emit derive from this index; scalar pins are validated fail-closed
// on every load so mirror drift cannot silently renumber the wire format.
package builtin
