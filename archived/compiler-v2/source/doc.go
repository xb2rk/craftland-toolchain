// Package source is the single IO boundary for project assets and EditorGen
// bytes. It reads every file exactly once, stores content plus a SHA-256
// digest, and exposes a case-insensitive lookup. Everything downstream
// consumes these pinned bytes; no later stage re-reads the disk.
package source
