package editorgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"craftland/compiler/internal/frontend/lexer"
)

// Grammar facts export (extension-v2 stage 1): one JSON
// document carrying every spelling/classification the
// formatter needs, assembled from its single owners —
// lexer keyword/operator tables, the description model
// (types/events/logic), the ECA->FC primitive map, and
// the stock wrap-set. The formatter consumes this file
// byte-exact (pinned hash); when stock grammar changes,
// the dialect/description here changes first and the
// formatter regenerates. Schema v1.

type factsKeywordGroups struct {
	Control     []string `json:"control"`
	Declaration []string `json:"declaration"`
	Operator    []string `json:"operator"`
	Special     []string `json:"special"`
	StorageType []string `json:"storageType"`
	Constant    []string `json:"constant"`
}

type factsType struct {
	Name       string `json:"name"`
	ScriptName string `json:"scriptName"`
	Kind       string `json:"kind"`
	ModuleLib  string `json:"moduleLib"`
	IntValue   *int64 `json:"intValue,omitempty"`
}

type factsEvent struct {
	Name       string `json:"name"`
	ScriptName string `json:"scriptName"`
	IntValue   *int64 `json:"intValue,omitempty"`
}

type factsDoc struct {
	Version int `json:"version"`
	Source  struct {
		DescriptionSHA256 string `json:"descriptionSha256"`
	} `json:"source"`
	Keywords    factsKeywordGroups `json:"keywords"`
	Operators   []string           `json:"operators"`
	Punctuation []string           `json:"punctuation"`
	Primitives  map[string]string  `json:"primitives"`
	WrapNames   []string           `json:"wrapNames"`
	Platforms   map[string]string  `json:"platforms"`
	Types       []factsType        `json:"types"`
	Events      []factsEvent       `json:"events"`
}

// GrammarFactsJSON renders the grammar facts document.
// descriptionPath empty uses the embedded stock copy.
func GrammarFactsJSON(descriptionPath string) (string, error) {
	var desc *Description
	var raw []byte
	var err error
	if descriptionPath != "" {
		desc, err = parseDescriptionFile(descriptionPath)
		if err != nil {
			return "", fmt.Errorf("editorgen: facts description: %w", err)
		}
		raw, err = os.ReadFile(descriptionPath)
		if err != nil {
			return "", err
		}
	} else {
		desc, err = embeddedDescription()
		if err != nil {
			return "", fmt.Errorf("editorgen: facts description: %w", err)
		}
		raw = embeddedDescriptionECAD
	}
	sum := sha256.Sum256(raw)

	lf := lexer.GrammarFacts()
	doc := factsDoc{
		Version: 1,
		Keywords: factsKeywordGroups{
			Control:     lf.Control,
			Declaration: lf.Declaration,
			Operator:    lf.Operator,
			Special:     lf.Special,
			StorageType: lf.StorageType,
			Constant:    lf.Constant,
		},
		Operators:   lf.Operators,
		Punctuation: lf.Punctuation,
		Primitives:  primitiveNames,
		Platforms: map[string]string{
			"client": "platform_client",
			"server": "platform_server",
		},
	}
	doc.Source.DescriptionSHA256 = hex.EncodeToString(sum[:])
	doc.WrapNames = append([]string(nil), wrapNamesList...)
	slices.Sort(doc.WrapNames)
	for _, name := range desc.Order {
		t := desc.Types[name]
		ft := factsType{
			Name: t.Name, ScriptName: t.ScriptName,
			Kind: t.Kind, ModuleLib: t.ModuleLib,
		}
		if t.HasInt {
			v := t.IntValue
			ft.IntValue = &v
		}
		doc.Types = append(doc.Types, ft)
	}
	for _, name := range desc.EventsOrder {
		ev := desc.Events[name]
		fe := factsEvent{Name: ev.Name, ScriptName: ev.ScriptName}
		if ev.HasInt {
			v := ev.IntValue
			fe.IntValue = &v
		}
		doc.Events = append(doc.Events, fe)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	return buf.String(), nil
}
