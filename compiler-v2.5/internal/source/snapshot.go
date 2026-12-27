package source

// File is one source file read exactly once into memory.
type File struct {
	Path string
	Data []byte
}

// Snapshot is an immutable compile input snapshot.
type Snapshot struct {
	Files []File
}
