package sema

import "craftland/compiler/internal/frontend/ast"

// Platform enforcement ports V1 bind/graph.go checkPlatform
// (audit 15.34) as one gate used at every check point the
// checker families reach: calls, listener binding, and
// property access (project, editor, and builtin properties —
// V1's bindProperty/bindEditorProperty/bindBuiltinProperty
// sites, all in the property-read path for reads and writes
// alike; there is no distinct replication point in V1, its
// replication.go checkPlatform sites are those property
// binds). Diagnostics keep V1's context-named codes
// verbatim. Enforcement itself is armed by the editor
// contract (EditorContract.EnforcePlatform in toolchain);
// session constructs the gate per graph context.

// Platform classifies a declaration's platform restriction.
type Platform uint8

const (
	PlatformAny Platform = iota
	PlatformServer
	PlatformClient
)

func (p Platform) String() string {
	switch p {
	case PlatformServer:
		return "server"
	case PlatformClient:
		return "client"
	}
	return ""
}

// PlatformFromDecorators derives a declaration's platform
// from its decorators (V1 declarationPlatform): exactly one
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

// PlatformPoint names one enforcement site. The set mirrors
// V1's checkPlatform call sites; checker families pass the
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
func (g PlatformGate) Check(target Platform, point PlatformPoint, name string) *PlatformViolation {
	if !g.Enforce || target == PlatformAny || g.Context == PlatformAny || target == g.Context {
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
