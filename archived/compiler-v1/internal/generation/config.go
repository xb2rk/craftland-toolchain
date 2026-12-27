package generation

// Generation-identity path/name constants shared by compiler, snapshot and
// the independent validator. Values are an external contract with the
// editor and on-disk snapshots.
const (
	EditorGenSymbolName = "EditorGenSymbol.json"
	ExtFCCB             = ".fccb"

	// RegistrationIDPrefix keeps the compiler's (mis)spelling,
	// REGISTERATION, in generated files; do not "correct" it.
	RegistrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"
)
