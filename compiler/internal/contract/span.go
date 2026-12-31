package contract

// FileID is a stable typed file identifier within one snapshot.
// The zero value NoFileID means "no snapshot file" (for example a
// toolchain load failure that happens before any snapshot exists).
type FileID uint32

const NoFileID FileID = 0

// Span is a source range. Offsets are byte-based; line/col are
// 1-based when known, and StartLine == 0 is the sentinel for "no
// position" (callers must not render a location for such spans).
//
// File and Path are a denormalized pair: the lexer sets both from
// the file it is scanning. Precedence rule: when File != NoFileID
// the snapshot identity (File) is authoritative and Path is display
// data; Path alone is the fallback for pre-snapshot diagnostics.
// Producers must never set the two from different files — every
// consumer in V3 read Path for display and File for identity
// lookup, so a disagreement would silently split the two views.
type Span struct {
	File      FileID
	Path      string
	StartByte int
	EndByte   int
	StartLine int
	StartCol  int
}
