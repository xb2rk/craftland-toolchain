package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// Platform enforcement ports bind/graph.go checkPlatform
// as one gate used at every check point the
// checker families reach: calls, listener binding, and
// property access (project, editor, and builtin properties —
// the bindProperty/bindEditorProperty/bindBuiltinProperty
// sites, all in the property-read path for reads and writes
// alike; there is no distinct replication point in, its
// replication.go checkPlatform sites are those property
// binds). Diagnostics keep the context-named codes
// verbatim. Enforcement itself is armed by the editor
// contract (EditorContract.EnforcePlatform in toolchain);
// session constructs the gate per graph context.

// Platform classifies a declaration's platform restriction.
type Platform uint8

const (
	PlatformAny Platform = iota
	PlatformServer
	PlatformClient
	// PlatformBoth is the graph context/target of a graph
	// carrying both platform decorators (stock probe
	// 2026-12-30): it matches no platform at the gate, not
	// even itself, for cross-graph references.
	PlatformBoth
)

func (p Platform) String() string {
	switch p {
	case PlatformServer:
		return "server"
	case PlatformClient:
		return "client"
	case PlatformBoth:
		return "both"
	}
	return ""
}

// PlatformFromDecorators derives a declaration's platform
// from its decorators: exactly one
// of [platform_client]/[platform_server] restricts; both or
// neither means unrestricted.
func PlatformFromDecorators(decs []ast.Decorator) Platform {
	client, server := false, false
	for _, d := range decs {
		if d.Kind != ast.DecoratorCustom {
			continue
		}
		switch d.Name {
		case "platform_client":
			client = true
		case "platform_server":
			server = true
		}
	}
	if client != server {
		if client {
			return PlatformClient
		}
		return PlatformServer
	}
	return PlatformAny
}

// GraphPlatform derives a graph's own platform context (and
// the platform its undecorated member funcs carry as call
// targets): client-only is client, server-only is server,
// undecorated defaults to server, and both decorators give
// PlatformBoth. Stock probe 2026-12-30: an undecorated graph
// calling a client graph is rejected, declare flags match
// the server graph, and every cross-graph call to/from a
// both-decorated graph is rejected.
func GraphPlatform(decs []ast.Decorator) Platform {
	client, server := false, false
	for _, d := range decs {
		if d.Kind != ast.DecoratorCustom {
			continue
		}
		switch d.Name {
		case "platform_client":
			client = true
		case "platform_server":
			server = true
		}
	}
	switch {
	case client && server:
		return PlatformBoth
	case client:
		return PlatformClient
	default:
		return PlatformServer
	}
}

// PlatformPoint names one enforcement site. The set mirrors
// the checkPlatform call sites; checker families pass the
// point they are checking at.
type PlatformPoint string

const (
	PointCall         PlatformPoint = "call"
	PointListener     PlatformPoint = "listener"
	PointPropertyRead PlatformPoint = "property_read"
)

func (p PlatformPoint) String() string {
	switch p {
	case PointCall, PointListener, PointPropertyRead:
		return string(p)
	}
	return "unknown"
}

// PlatformViolation is one rejected cross-platform access.
type PlatformViolation struct {
	Code    string
	Point   PlatformPoint
	Name    string
	Context Platform
	Target  Platform
}

// PlatformGate evaluates cross-platform access for one graph
// context. Enforce mirrors EditorContract.EnforcePlatform.
type PlatformGate struct {
	Context Platform
	Enforce bool
}

// Check returns the violation for accessing a target of the
// given platform from this context, or nil when allowed: no
// restriction either side, same platform, or enforcement off.
// A both-decorated graph context or target matches nothing —
// not even another both graph (stock probe 2026-12-30).
func (g PlatformGate) Check(target Platform, point PlatformPoint, name string) *PlatformViolation {
	if !g.Enforce || target == PlatformAny || g.Context == PlatformAny {
		return nil
	}
	if g.Context == PlatformBoth || target == PlatformBoth {
		return &PlatformViolation{
			Code: "Error_CallNonServerMetaWithServer", Point: point, Name: name,
			Context: g.Context, Target: target,
		}
	}
	if target == g.Context {
		return nil
	}
	code := "Error_CallNonServerMetaWithServer"
	if g.Context == PlatformClient {
		code = "Error_CallNonClientMetaWithClient"
	}
	return &PlatformViolation{
		Code: code, Point: point, Name: name,
		Context: g.Context, Target: target,
	}
}

// OK reports whether the access is allowed.
func (g PlatformGate) OK(target Platform, point PlatformPoint, name string) bool {
	return g.Check(target, point, name) == nil
}

// platformMessage renders a violation with stock's sentence
// (catalog templates for the two context codes), so the
// diagnostic text matches what stock prints, plus the typed
// kind the presentation layer maps back to the stock code.
func platformMessage(v *PlatformViolation) (string, contract.DiagKind) {
	if v.Code == "Error_CallNonClientMetaWithClient" {
		return "Cannot access a server-only API, event or property from a client script: " + v.Name, DiagKindPlatformServerOnly
	}
	return "Cannot access a client-only API, event or property from a server script: " + v.Name, DiagKindPlatformClientOnly
}
