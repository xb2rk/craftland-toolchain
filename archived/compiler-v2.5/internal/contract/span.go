package contract

// FileID is a stable typed file identifier within one snapshot.
type FileID uint32

const NoFileID FileID = 0

// Span is a source range. Offsets are byte-based; line/col are 1-based when known.
type Span struct {
	File      FileID
	Path      string
	StartByte int
	EndByte   int
	StartLine int
	StartCol  int
}
