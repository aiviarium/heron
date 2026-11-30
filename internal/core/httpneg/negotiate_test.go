package httpneg

import "testing"

// reports is GET /v1/reports/:id of the spec's reports example: the data
// call answers JSON or CBOR and leaves produces out, and each rendering
// answers its own type.
var reports = []Offer{
	{Produces: []string{"application/json", "application/cbor"}, Default: true},
	{Produces: []string{"text/markdown"}},
	{Produces: []string{"text/html"}},
	{Produces: []string{"application/pdf"}},
}

// parcels is POST /v1/parcels: a JSON label request, or CSV rows.
var parcels = []Offer{
	{Accepts: []string{"application/json"}, Produces: []string{"application/json"}, Default: true},
	{Accepts: []string{"text/csv"}, Produces: []string{"application/json"}, Default: true},
}

func TestChooseByAccept(t *testing.T) {
	for _, tc := range []struct {
		accept string
		offer  int
		media  string
	}{
		{"", 0, "application/json"},                                      // no Accept: the default
		{"*/*", 0, "application/json"},                                   // */*: the default
		{"text/markdown", 1, "text/markdown"},                            // an exact type
		{"text/*", 1, "text/markdown"},                                   // a range: ties go to the order written
		{"text/*, text/html", 2, "text/html"},                            // the more specific range wins
		{"text/markdown;q=0.5, text/html", 2, "text/html"},               // q-values count
		{"text/html;q=0, text/*", 1, "text/markdown"},                    // q=0 excludes
		{"application/cbor", 0, "application/cbor"},                      // the default's second type
		{"application/pdf;q=0.9, */*;q=0.1", 3, "application/pdf"},       // a lower q for the rest
		{"*/*;q=0.1, application/pdf;q=0.9", 3, "application/pdf"},       // in any order
		{"TEXT/Markdown", 1, "text/markdown"},                            // case doesn't matter
		{"text/html;level=1;q=0.8, text/markdown;q=0.7", 2, "text/html"}, // parameters before q
		{"text/markdown, */*;q=0", 1, "text/markdown"},                   // */*;q=0 leaves the named ones
		{"image/*, application/*;q=0.2", 0, "application/json"},          // ranges tie: the order written
	} {
		ch := Choose(reports, "", tc.accept)
		if ch.Status != 0 || ch.Offer != tc.offer || ch.MediaType != tc.media {
			t.Errorf("Accept %q: got offer %d %s status %d, want %d %s", tc.accept, ch.Offer, ch.MediaType, ch.Status, tc.offer, tc.media)
		}
		if ch.Header["Vary"] != "Accept" {
			t.Errorf("Accept %q: Vary %q", tc.accept, ch.Header["Vary"])
		}
	}
}

func TestNotAcceptable(t *testing.T) {
	for _, accept := range []string{"image/png", "text/*;q=0, application/*;q=0", "*/*;q=0"} {
		ch := Choose(reports, "", accept)
		if ch.Status != 406 || ch.Offer != -1 || ch.Header["Content-Type"] != "" {
			t.Errorf("Accept %q: got %+v, want 406", accept, ch)
		}
		if ch.Header["Vary"] != "Accept" {
			t.Errorf("a 406 sends Vary: Accept, got %q", ch.Header["Vary"])
		}
	}
}

func TestChooseByContentType(t *testing.T) {
	for _, tc := range []struct {
		ct    string
		offer int
	}{
		{"application/json", 0},
		{"application/json; charset=utf-8", 0}, // parameters don't count
		{"text/csv", 1},
		{"Text/CSV", 1},
	} {
		ch := Choose(parcels, tc.ct, "")
		if ch.Status != 0 || ch.Offer != tc.offer {
			t.Errorf("Content-Type %q: got %+v, want offer %d", tc.ct, ch, tc.offer)
		}
		if ch.Header["Vary"] != "Accept, Content-Type" {
			t.Errorf("Content-Type %q: Vary %q, want Accept, Content-Type", tc.ct, ch.Header["Vary"])
		}
	}
}

func TestUnsupportedMediaType(t *testing.T) {
	for _, ct := range []string{"application/xml", ""} {
		ch := Choose(parcels, ct, "application/json")
		if ch.Status != 415 || ch.Offer != -1 {
			t.Errorf("Content-Type %q: got %+v, want 415", ct, ch)
		}
		if ch.Header["Accept"] != "application/json, text/csv" {
			t.Errorf("a 415 lists what the route takes in Accept, got %q", ch.Header["Accept"])
		}
	}
	// Content-Type is checked before Accept: a request no entry takes is
	// 415 even when nothing would be acceptable either.
	if ch := Choose(parcels, "application/xml", "image/png"); ch.Status != 415 {
		t.Errorf("got %d, want 415 before 406", ch.Status)
	}
	// An accepts range takes the types it covers.
	photo := []Offer{{Accepts: []string{"image/*"}, Produces: []string{"application/json"}, Default: true}}
	if ch := Choose(photo, "image/png", ""); ch.Offer != 0 {
		t.Errorf("image/* doesn't take image/png: %+v", ch)
	}
}

func TestContentType(t *testing.T) {
	for media, want := range map[string]string{
		"text/markdown":            "text/markdown; charset=utf-8",
		"text/html":                "text/html; charset=utf-8",
		"text/csv; charset=latin1": "text/csv; charset=latin1",
		"application/json":         "application/json",
		"application/pdf":          "application/pdf",
	} {
		if got := ContentType(media); got != want {
			t.Errorf("ContentType(%q) = %q, want %q", media, got, want)
		}
	}
	if ch := Choose(reports, "", "text/markdown"); ch.Header["Content-Type"] != "text/markdown; charset=utf-8" {
		t.Errorf("the chosen text type's Content-Type is %q", ch.Header["Content-Type"])
	}
}

func TestDefaultOnlyForAnyRange(t *testing.T) {
	// Without a default, */* and no Accept go to the first written.
	noDefault := []Offer{{Produces: []string{"text/markdown"}}, {Produces: []string{"text/html"}}}
	if ch := Choose(noDefault, "", ""); ch.Offer != 0 {
		t.Errorf("got %d, want the first written", ch.Offer)
	}
	// The default written last still answers */*.
	last := []Offer{{Produces: []string{"text/markdown"}}, {Produces: []string{"application/json"}, Default: true}}
	if ch := Choose(last, "", "*/*"); ch.Offer != 1 {
		t.Errorf("got %d, want the default", ch.Offer)
	}
	// A type range doesn't prefer the default: the order written decides.
	if ch := Choose(last, "", "text/*, application/*"); ch.Offer != 0 {
		t.Errorf("got %d, want the first written", ch.Offer)
	}
}
