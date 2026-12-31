# validate-semantic fixture

The valid bundle is constructed in code by
`compiler/internal/validate/validate_test.go` (setupValid):
one component assembly (type 100001, prop 100201, event
100301, enum 100401), graphs Main/Uses with a cross-graph
InvokeGraphFunc link, and a ScriptManifest row set. Each
negative control mutates one fact of that bundle and asserts
the validator rejects it with the pinned message. No binary
blobs are committed: the fixture is the generator, mirroring
V1's setupValid approach.
