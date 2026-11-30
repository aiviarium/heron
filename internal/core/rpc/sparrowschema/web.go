package sparrowschema

import "sync"

// WebFacetName is the name of facet 1.
const WebFacetName = "sparrow.web"

// WebFacet returns facet 1, sparrow.web (core 9.4): version 1.0.0, and one
// service 0 "Client" with the notification method 0 "moduleRejected",
// whose input is a list of strings (module id, version, reason).
func WebFacet() *Facet {
	return &Facet{
		ID:      WebFacetID,
		Name:    WebFacetName,
		Version: "1.0.0",
		Types:   []TypeDef{},
		Services: []Service{{
			ID:   0,
			Name: "Client",
			Methods: []Method{{
				ID:     0,
				Name:   "moduleRejected",
				Input:  ListOf(Named(TypeString)),
				Output: Named(TypeUnit),
				Errors: []uint64{},
				Flags:  MethodNotification,
			}},
		}},
		Sigils:  []Sigil{},
		Retired: []Retired{},
	}
}

var webHash = sync.OnceValue(func() []byte {
	h, err := WebFacet().Hash()
	if err != nil {
		panic(err)
	}
	return h
})

// WebFacetHash returns the facet hash of sparrow.web.
func WebFacetHash() []byte { return append([]byte{}, webHash()...) }
