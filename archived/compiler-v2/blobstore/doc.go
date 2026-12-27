// Package blobstore is the single bounded IO boundary for every cache and log
// write in compiler-v2 (D-057). It enforces a combined quota with age-first /
// quota-second eviction, rotates logs at the writer, publishes blobs atomically
// without fsync on rebuildable data, and uses kernel-released try-locks.
package blobstore
