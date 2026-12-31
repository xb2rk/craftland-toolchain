// Package validate independently checks emitted OB56 graph bytes against the
// pinned dialect descriptor. It depends only on contract/dialect/wire, never
// on emit/bind/lower (independent-validation boundary).
package validate
