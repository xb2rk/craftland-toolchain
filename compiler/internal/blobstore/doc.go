// Package blobstore is the single bounded IO boundary for
// compiler caches (Phase 9.1a): content-keyed blob entries with
// integrity framing, atomic publish, try-lock writers and
// age+quota purge. It is a leaf package (stdlib only) — key
// construction and payload codecs belong to callers (session
// cache levels build keys with DiskCacheKey over generation
// digests, source digests and format versions). Cache roots
// are resolved by callers (cmd: $CRAFTLAND_CACHE_DIR or the
// user cache dir's craftland-toolchain/cache); the store
// itself never interprets environment or compiler state.
package blobstore
