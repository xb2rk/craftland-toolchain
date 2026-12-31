package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
)

// APIKey identifies one intrinsic API join by stock library and
// API name. Emit synthesizes calls to these names from operator
// and member shapes; the IDs themselves are F1 facts joined from
// the mirror by session (D4 frozen table), never resolved by
// emit at encode time.
type APIKey struct {
	Library string
	Name    string
}

// IntrinsicAPINames lists every (library, name) emit may resolve
// for synthesized calls: the fixed replication/connect names,
// the collection ABI read/write names, and every vector ABI
// constructor/axis/binary intrinsic name across the vector
// carriers. The list is derived from the same spec tables the
// emit paths read, so it cannot drift from them by omission.
func IntrinsicAPINames() []APIKey {
	seen := map[APIKey]bool{}
	var out []APIKey
	add := func(library, name string) {
		if name == "" {
			return
		}
		k := APIKey{Library: library, Name: name}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	add("", "GetReplicationData")
	add("", "SetReplicationData")
	add("", "Connect")
	for _, fam := range []dialect.GenericFamily{dialect.FamilyList, dialect.FamilyMap} {
		if spec, ok := sema.CollectionABISpec(fam); ok {
			add(spec.Library, spec.Read)
			add(spec.Library, spec.Write)
		}
	}
	for _, carrier := range []dialect.BuiltinType{dialect.BuiltinVector2, dialect.BuiltinVector3, dialect.BuiltinQuaternion} {
		spec, ok := sema.VectorABISpec(sema.ScalarType(carrier))
		if !ok {
			continue
		}
		add("Math.fcc", spec.Constructor)
		for _, ax := range spec.Axes {
			add("Math.fcc", ax.Read)
			add("Math.fcc", ax.Write)
		}
		for _, name := range spec.Binary {
			add("Math.fcc", name)
		}
	}
	return out
}

// BuildIntrinsicAPIs joins the intrinsic name universe against
// a resolver (session passes Registry.APIID) into the frozen
// table emit reads. Unresolved names are omitted; emit
// diagnoses a miss at the call site if it ever needs one.
func BuildIntrinsicAPIs(resolve func(library, name string) (dialect.ID, bool)) map[APIKey]dialect.ID {
	out := make(map[APIKey]dialect.ID)
	for _, k := range IntrinsicAPINames() {
		if id, ok := resolve(k.Library, k.Name); ok && id != 0 {
			out[k] = id
		}
	}
	return out
}
