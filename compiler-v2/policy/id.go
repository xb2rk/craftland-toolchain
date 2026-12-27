package policy

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
)

// Key-addressed ID allocation (V1 alloc/alloc.go:141-181 proven).
// Adding/removing/reordering unrelated graph bodies never changes an existing
// symbol ID, which is the prerequisite for deterministic partial rebuilds.
const (
	AllocFloor  = 100000
	StableMaxID = (uint64(1) << 53) - 1

	// maxCollisionRounds bounds the keyed-salt probe in StableID;
	// exhausting it sets Exceeded and fails closed (V1 alloc StableID).
	maxCollisionRounds = 1024
)

// IDSpace names the derivation domain of a key-addressed ID.
type IDSpace string

const (
	SpaceType    IDSpace = "type"
	SpaceProp    IDSpace = "prop"
	SpaceEvent   IDSpace = "event"
	SpaceDerived IDSpace = "derived"
)

// IDPolicy is the single owner of deterministic symbol/type ID assignment.
// It is pure (no IO/env/goroutines) and fails closed on range exhaustion or
// post-freeze allocation.
type IDPolicy struct {
	SeedEff  uint64
	types    map[string]uint64
	props    map[string]uint64
	events   map[string]uint64
	derived  map[string]DerivedType
	fixed    map[string]uint64
	reserved map[uint64]bool
	taken    map[uint64]string
	frozen   bool
	missing  map[string]bool
	Exceeded bool
}

type DerivedType struct {
	Kind string
	Key  string
	ID   uint64
}

// New builds an IDPolicy with effective seed max(seed, AllocFloor).
func New(seed uint64) *IDPolicy {
	eff := seed
	if eff < AllocFloor {
		eff = AllocFloor
	}
	return &IDPolicy{
		SeedEff: eff,
		types:   map[string]uint64{}, props: map[string]uint64{},
		events: map[string]uint64{}, derived: map[string]DerivedType{},
		fixed: map[string]uint64{}, reserved: map[uint64]bool{},
		taken: map[uint64]string{}, missing: map[string]bool{},
	}
}

func (p *IDPolicy) key(space IDSpace, name string) string { return string(space) + "\x00" + name }

// SetFixed pins a single evidence-backed ID override; callers must supply the
// fact proving the override before invoking this.
func (p *IDPolicy) SetFixed(space IDSpace, name string, id uint64) {
	if id > StableMaxID || (id != 0 && id <= p.SeedEff) {
		return
	}
	p.fixed[p.key(space, name)] = id
}

// Reserve marks editor-generated IDs as unavailable for allocation.
func (p *IDPolicy) Reserve(id uint64) {
	if id != 0 {
		p.reserved[id] = true
	}
}

func (p *IDPolicy) isTaken(id uint64) bool {
	return p.reserved[id] || p.taken[id] != ""
}

func stableHash64(space IDSpace, name string, salt uint64) uint64 {
	h := sha256.New()
	_, _ = h.Write([]byte(string(space) + "\x00" + name + "\x00"))
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], salt)
	_, _ = h.Write(b[:])
	return binary.BigEndian.Uint64(h.Sum(nil)[:8])
}

// Allocate derives a key-addressed ID in (SeedEff, 2^53-1] with deterministic
// probing over reserved/colliding slots. Post-freeze misses are recorded in
// MissingTypes and return 0 (never an order-dependent ID).
func (p *IDPolicy) Allocate(space IDSpace, name string) uint64 {
	k := p.key(space, name)
	if id, ok := p.fixed[k]; ok {
		p.taken[id] = k
		return id
	}
	switch space {
	case SpaceType:
		if id, ok := p.types[name]; ok {
			return id
		}
	case SpaceProp:
		if id, ok := p.props[name]; ok {
			return id
		}
	case SpaceEvent:
		if id, ok := p.events[name]; ok {
			return id
		}
	case SpaceDerived:
		if d, ok := p.derived[name]; ok {
			return d.ID
		}
	}
	if p.frozen {
		p.missing[k] = true
		return 0
	}
	minID := p.SeedEff + 1
	span := StableMaxID - minID + 1
	// Keyed-salt derivation: the slot for (space,name) is a pure function of
	// the key, reserved EditorGen IDs and the seed — never of allocation order.
	// A collision with an already-taken key fails closed instead of shifting.
	for salt := uint64(0); salt < maxCollisionRounds; salt++ {
		id := minID + (stableHash64(space, name, salt) % span)
		if p.reserved[id] {
			continue
		}
		if owner, exists := p.taken[id]; exists && owner != k {
			// Keyed-salt probe (V1 alloc.go StableID): try the next salt
			// deterministically; exhausting all salts sets Exceeded below.
			continue
		}
		p.taken[id] = k
		switch space {
		case SpaceType:
			p.types[name] = id
		case SpaceProp:
			p.props[name] = id
		case SpaceEvent:
			p.events[name] = id
		case SpaceDerived:
			p.derived[name] = DerivedType{Kind: string(space), Key: name, ID: id}
		}
		return id
	}
	p.Exceeded = true
	return 0
}

// InternDerived interns a derived type by (kind, structural key), keeping
// the structural kind (List/Map/Tuple/FuncSig) on the derived record.
func (p *IDPolicy) InternDerived(kind, key string) uint64 {
	name := kind + "\x00" + key
	id := p.Allocate(SpaceDerived, name)
	if d, ok := p.derived[name]; ok {
		d.Kind = kind
		p.derived[name] = d
	}
	return id
}

// Freeze makes the type table immutable before lowering/parallel emission.
func (p *IDPolicy) Freeze() { p.frozen = true }

func (p *IDPolicy) MissingTypes() []string {
	out := make([]string, 0, len(p.missing))
	for k := range p.missing {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ObjectEncoding records the two distinct object ID spellings in stock:
// 0 in the symbol table / PinObject, 1 in graph parameter and return encoding.
const (
	ObjectSymbolID = 0
	ObjectGraphID  = 1
)

// GenericFamily records ABI tags for erased generic family declarations
// (UgcType.Declare=16, GenericsID), which differ from mirror component IDs
// (List=19, Map=217). Confirmed by V1 emit/tuple.go:637 and IDA
// CompileFunctionReturnTypeID @ 0x84bd60.
const (
	GenericList = 1
	GenericMap  = 216
)

func GenericFamily(name string) (uint64, error) {
	switch name {
	case "List":
		return GenericList, nil
	case "Map":
		return GenericMap, nil
	default:
		return 0, fmt.Errorf("policy: unknown erased generic family %q", name)
	}
}
