package bind

import "fmt"

// IDSpace classifies a canonical binding namespace.
type IDSpace string

const (
	TypeSpace  IDSpace = "type"
	PropSpace  IDSpace = "owner.property"
	EventSpace IDSpace = "event"
	ApiSpace   IDSpace = "api"
	TupleSpace IDSpace = "tuple"
)

// Bindings maps ID spaces to ID->name Bindings for canonical parity.
type Bindings map[IDSpace]map[uint64]string

// Bind records one ID->name binding, rejecting conflicts.
func (b Bindings) Bind(space IDSpace, id uint64, name string) error {
	if id == 0 || name == "" {
		return fmt.Errorf("invalid %s binding %d=%q", space, id, name)
	}
	if b[space] == nil {
		b[space] = map[uint64]string{}
	}
	if old, exists := b[space][id]; exists && old != name {
		return fmt.Errorf("%s %d resolves to both %q and %q", space, id, old, name)
	}
	b[space][id] = name
	return nil
}
