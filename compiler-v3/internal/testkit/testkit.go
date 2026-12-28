// Package testkit holds shared hermetic fixtures for tests in
// other packages. Production code must never import it (enforced
// by archguard, like parity).
package testkit

// MirrorJSON is the shared hermetic builtin mirror: scalar
// components with OB56-pin IDs plus the NativePrint API handle.
const MirrorJSON = `{
  "FileSpaces": [
    {"Path": "StdLibrary.fcc", "Symbol": {
      "Components": [
        {"ID": 0, "Name": "object", "Props": null},
        {"ID": 2, "Name": "bool", "Props": null},
        {"ID": 3, "Name": "int", "Props": null},
        {"ID": 4, "Name": "float", "Props": null},
        {"ID": 5, "Name": "string", "Props": null},
        {"ID": 69, "Name": "BigFloat", "Props": null},
        {"ID": 87, "Name": "Color", "Props": null},
        {"ID": 108, "Name": "int64", "Props": null},
        {"ID": 180, "Name": "Property", "Props": null},
        {"ID": 240, "Name": "entity", "Props": null},
        {"ID": 358, "Name": "EventID", "Props": null}
      ],
      "APIs": [{"Name": "NativePrint", "ID": 700}]
    }}
  ]
}`

// MirrorPin is the SHA-256 of the installed OB56 BuiltinSymbol.json
// (docs/REFERENCE-INDEX.json). Single source for corpus tests.
const MirrorPin = "655E0099AD23AD1131EC72F846E4D4797BC2848196A2F93FB40A0ACD8E1898BA"

// StdLibSource is the matching StdLibrary.fcc stub source.
const StdLibSource = "func NativePrint(s string)\n"
