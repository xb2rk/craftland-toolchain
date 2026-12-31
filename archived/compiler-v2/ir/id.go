package ir

// Distinct ID types prevent mixing integer handles across namespaces at
// compile time. Zero is reserved as invalid/absent for every kind.
type (
	NodeID   uint64
	SymbolID uint64
	TypeID   uint64
	GraphID  uint64
	SlotID   uint64
)

func (id NodeID) IsValid() bool   { return id != 0 }
func (id SymbolID) IsValid() bool { return id != 0 }
func (id TypeID) IsValid() bool   { return id != 0 }
func (id GraphID) IsValid() bool  { return id != 0 }
func (id SlotID) IsValid() bool   { return id != 0 }
