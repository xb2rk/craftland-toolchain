package ob56

import "testing"

func TestStockSeq_KnownMiniIDs(t *testing.T) {
	// REA/Ghidra confirmed: GenCustomUID = ++global counter (FCBaseCompiler.go:72).
	// Live stock oracle mini (UIDSeed=100017, EditorGenSymbol.json from PVZ project):
	// MyInt(alias)=100484, Widget(component)=100531, Value(prop)=100532, Label(prop)=100533.
	// Gap of 46 IDs between MyInt and Widget corresponds to graph-compilation allocations
	// (not yet ported into v2 allocator calls).
	a := &IDAlloc{Mode: IDModeStockSeq, Counter: 100483}
	if got := a.ID("alias","MyInt"); got != 100484 { t.Fatalf("MyInt=%d", got) }
	// simulate 46 graph-compilation IDs consumed by stock between Alias and Comp
	for i:=0;i<46;i++ { a.Counter++ }
	if got := a.ID("component","Widget"); got != 100531 { t.Fatalf("Widget=%d", got) }
	if got := a.ID("prop","Widget.Value"); got != 100532 { t.Fatalf("Value=%d", got) }
	if got := a.ID("prop","Widget.Label"); got != 100533 { t.Fatalf("Label=%d", got) }
}
