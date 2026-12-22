package compiler

import "craftland/compiler/internal/emit"

// graphCacheAdapter adapts the incremental L2 store to the narrow
// emit.GraphCache surface used by bundle assembly.
type graphCacheAdapter struct{ inner *l2GraphCache }

func graphCacheAdapterOf(c *l2GraphCache) emit.GraphCache {
	if c == nil {
		return nil
	}
	return graphCacheAdapter{c}
}

func (a graphCacheAdapter) LoadGraph(key, file, sourceDigest, interfaceDigest string) (*emit.GraphCacheEntry, bool) {
	entry, ok := a.inner.load(key, file, sourceDigest, interfaceDigest)
	if !ok {
		return nil, false
	}
	return &emit.GraphCacheEntry{
		File:            entry.file,
		SourceDigest:    entry.sourceDigest,
		InterfaceDigest: entry.interfaceDigest,
		GraphBytes:      entry.graphBytes,
		Row:             entry.row,
		Facts:           entry.facts,
		Derived:         entry.derived,
	}, true
}

func (a graphCacheAdapter) RejectGraph(key string) { a.inner.reject(key) }

func (a graphCacheAdapter) StoreGraph(key string, entry *emit.GraphCacheEntry) bool {
	return a.inner.store(key, &l2GraphEntry{
		file:            entry.File,
		sourceDigest:    entry.SourceDigest,
		interfaceDigest: entry.InterfaceDigest,
		graphBytes:      entry.GraphBytes,
		row:             entry.Row,
		facts:           entry.Facts,
		derived:         entry.Derived,
	})
}

func (a graphCacheAdapter) GraphStats() emit.GraphCacheStats {
	s := a.inner.stats()
	return emit.GraphCacheStats{Hits: s.Hits, Misses: s.Misses, Corrupt: s.Corrupt, Stores: s.Stores}
}
