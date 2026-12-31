// Package dialect owns the compiler's vocabulary: carrier facts
// (one row per builtin), the ID-space constants, and related
// generation vocabulary. Other packages read facts from here; they
// never re-derive or copy them — the archguard bans redeclaring
// the ID-space literals anywhere else.
//
// Provenance rule: the ID-space constants in this package predate
// OB56 (they come from the OB55-era compiler and were carried
// unchanged into OB56). Name and document them by what they are
// (IDFloor), never as OB56-introduced features.
package dialect
