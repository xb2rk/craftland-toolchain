package cache

// Key is a content-addressed cache identity.
//
// We hash content + model version + options so a cache hit is only possible
// when the meaning of the output would be identical. Keys are plain strings to
// keep the cache backend dumb; the construction rule lives with the caller.
type Key string

// Store is the minimal cache contract.
// M0 only defines the boundary; a real content-addressed L1/L2 lands in M3.
// Values are opaque bytes so the cache does not couple to IR types.
type Store interface {
	Get(key Key) (value []byte, ok bool, err error)
	Put(key Key, value []byte) error
}
