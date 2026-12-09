package sprite

import "fmt"

// BuiltinThemes returns all bundled data-driven species packs loaded from
// embedded JSON files (pkg/buddy/packs/*.json). Adding new creatures or
// evolution lines requires only dropping validated JSON packs—zero Go hardcoding.
func BuiltinThemes() []*Theme {
	themes, err := LoadEmbeddedSpeciesPacks()
	if err != nil {
		panic(fmt.Sprintf("failed to load embedded species packs: %v", err))
	}
	return themes
}
