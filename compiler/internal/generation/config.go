package generation

// Generation-identity path/name constants. Single source of truth:
// internal/wrapper/config.go aliases these values (wrapper code
// writes these files, this package reads them). String values are
// byte-for-byte identical to v1: snapshot file names and the
// registration prefix are an external contract with the editor /
// compiler and with existing on-disk snapshots.
const (
	EditorGenSymbolName = "EditorGenSymbol.json"
	FCConfigName        = "fcconfig.json"
	LibrariesDirName    = "Libraries"
	AssetsDirName       = "Assets"
	FpIndexDirName      = "fpindex" // v2: <cacheRoot>/fpindex/<fpIndexNameForCwd>.json
	ExtFCCB             = ".fccb"

	FpIndexVersion = 1

	// ScriptManifestName is the compiled output manifest file name
	// (single source; internal/wrapper/config.go aliases it).
	ScriptManifestName = "ScriptManifest.json"

	// RegistrationIDPrefix keeps the compiler's (mis)spelling,
	// REGISTERATION, in generated files; do not "correct" it.
	RegistrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"

	CompiledDirName      = "compiled"
	EditorGenDirName     = "editorGen"
	StringCollectionName = "StringCollection.json"
	SnapshotStdoutName   = "stdout.bin"
	SnapshotStderrName   = "stderr.bin"
	// ContractsNormalizedName is written only when a contractNorm map is supplied.
	ContractsNormalizedName = "contracts-normalized.json"

	// DefaultBoundary is the multipart boundary passed to isolated
	// (merge/stub) compiles when the invocation carries no -bnd (v1 value).
	DefaultBoundary = "-----------boundary-----------"

	// EnvParallelIsoDebug dumps both canonical forms to
	// <cacheRoot>/parallel-canon-debug/ when the parallel oracle rejects
	// a shard (canon-mismatch). Default OFF.
	EnvParallelIsoDebug = "FCC_V2_PARALLEL_ISO_DEBUG"
	// EnvStubShadow enables the stub-shadow path (wrapper v1 spelling).
	EnvStubShadow = "FCC_STUB_SHADOW"
)

// RegFingerprintExts are the extensions whose content feeds the
// registration fingerprint suffix.
var RegFingerprintExts = map[string]bool{
	".prefab": true,
	".ui":     true,
	".scene":  true,
	".fab":    true,
}

// InputHashExts are the source extensions hashed for the cache key
// (plus their ".meta" sidecars).
var InputHashExts = map[string]bool{
	".fcg":  true,
	".fcc":  true,
	".fcgt": true,
}
