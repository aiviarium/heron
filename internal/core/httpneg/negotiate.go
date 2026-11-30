// Package httpneg chooses the entry of a negotiated HTTP route that
// answers a request, by its Content-Type and Accept, following the content
// negotiation of RFC 9110 (sections 8.3, 12.4.2, 12.5.1 and 15.5.7, 15.5.16).
//
// Entries of an http.binding that share a method and route form one
// negotiated route; each is an Offer here. std/http has no transport yet,
// so nothing in heron serves these routes: this package is what the HTTP
// transport will dispatch with, and what the docs' grid describes.
package httpneg

import (
	"mime"
	"sort"
	"strconv"
	"strings"
)

// Offer is one entry of a negotiated route.
type Offer struct {
	// Accepts are the media types its request body may be written in;
	// none for a request without a body.
	Accepts []string
	// Produces are the media types it answers with, in order.
	Produces []string
	// Default marks the entry that leaves `produces` out, which answers
	// `*/*` and requests without Accept.
	Default bool
}

// Choice is what a negotiated route answers a request with.
type Choice struct {
	// Offer is the index of the chosen offer, or -1 with Status 406 or
	// 415.
	Offer int
	// Status is 0 when an offer was chosen, else 406 (Not Acceptable) or
	// 415 (Unsupported Media Type).
	Status int
	// MediaType is the chosen response media type, as "text/markdown".
	MediaType string
	// Header holds the response headers the choice sets: Vary always,
	// Content-Type when an offer is chosen, Accept with a 415.
	Header map[string]string
}

// Choose picks the offer that answers a request with the given
// Content-Type and Accept header values ("" when absent):
//
//   - Keep the offers whose Accepts match the Content-Type; a request
//     without one matches the offers without a body. None left: 415, with
//     an Accept header listing what the route takes.
//   - Choose by Accept: q-values count, q=0 excludes, the most specific
//     range that matches a media type gives its quality, and among equal
//     qualities a more specific range wins (text/markdown over text/* over
//     */*), then the default offer for a range of */*, then the order
//     written. No Accept is */*. Nothing acceptable: 406.
//
// Every choice sends Vary: Accept, plus Content-Type when the offers
// differ in what they take. The Content-Type is the chosen media type,
// with charset=utf-8 for text.
func Choose(offers []Offer, contentType, accept string) Choice {
	ch := Choice{Offer: -1, Header: map[string]string{}}
	ch.Header["Vary"] = "Accept"
	if requestNegotiated(offers) {
		ch.Header["Vary"] = "Accept, Content-Type"
	}

	ct := mediaType(contentType)
	var kept []int
	for i, o := range offers {
		if takes(o, ct) {
			kept = append(kept, i)
		}
	}
	if len(kept) == 0 {
		ch.Status = 415
		if a := strings.Join(allAccepts(offers), ", "); a != "" {
			ch.Header["Accept"] = a
		}
		return ch
	}

	ranges := ParseAccept(accept)
	type cand struct {
		offer, order int
		media        string
		q            float64
		spec         int
		def          bool
	}
	var best *cand
	order := 0
	for _, i := range kept {
		for _, m := range offers[i].Produces {
			order++
			q, spec, ok := quality(ranges, m)
			if !ok || q <= 0 {
				continue
			}
			c := cand{offer: i, order: order, media: m, q: q, spec: spec, def: offers[i].Default}
			if best == nil || better(c.q, c.spec, c.def, best.q, best.spec, best.def) {
				cc := c
				best = &cc
			}
		}
	}
	if best == nil {
		ch.Status = 406
		return ch
	}
	ch.Offer, ch.MediaType = best.offer, best.media
	ch.Header["Content-Type"] = ContentType(best.media)
	return ch
}

// better reports whether a candidate beats the best so far; a tie keeps
// the one written first.
func better(q float64, spec int, def bool, bq float64, bspec int, bdef bool) bool {
	if q != bq {
		return q > bq
	}
	if spec != bspec {
		return spec > bspec
	}
	if spec == 1 && def != bdef {
		// Only */* matched: the default entry answers it.
		return def
	}
	return false
}

// ContentType is the Content-Type of a response of a media type: the type
// itself, with charset=utf-8 for text.
func ContentType(media string) string {
	if strings.HasPrefix(strings.ToLower(media), "text/") && !strings.Contains(strings.ToLower(media), "charset=") {
		return media + "; charset=utf-8"
	}
	return media
}

// Range is one media range of an Accept header.
type Range struct {
	Type, Subtype string
	Q             float64
}

// Specificity is 3 for a full media type, 2 for type/*, 1 for */*.
func (r Range) Specificity() int {
	switch {
	case r.Type == "*":
		return 1
	case r.Subtype == "*":
		return 2
	}
	return 3
}

// Matches reports whether the range covers a media type.
func (r Range) Matches(media string) bool {
	t, s, ok := strings.Cut(mediaType(media), "/")
	if !ok {
		return false
	}
	return (r.Type == "*" || r.Type == t) && (r.Subtype == "*" || r.Subtype == s)
}

// ParseAccept reads an Accept header's media ranges, with their q-values;
// an empty or absent header is */*. A range that doesn't parse is left
// out, and a q that doesn't parse counts as 1.
func ParseAccept(h string) []Range {
	if strings.TrimSpace(h) == "" {
		return []Range{{Type: "*", Subtype: "*", Q: 1}}
	}
	var out []Range
	for _, part := range strings.Split(h, ",") {
		fields := strings.Split(part, ";")
		t, s, ok := strings.Cut(strings.ToLower(strings.TrimSpace(fields[0])), "/")
		if !ok || t == "" || s == "" || t == "*" && s != "*" {
			continue
		}
		r := Range{Type: t, Subtype: s, Q: 1}
		for _, p := range fields[1:] {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if strings.EqualFold(strings.TrimSpace(k), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					r.Q = min(max(q, 0), 1)
				}
				break // what follows q is accept-ext
			}
		}
		out = append(out, r)
	}
	// The most specific ranges first, so the first match gives the quality.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Specificity() > out[j].Specificity() })
	return out
}

// quality is the q-value the most specific matching range gives a media
// type, with that range's specificity; ok is false when none matches.
func quality(ranges []Range, media string) (q float64, spec int, ok bool) {
	for _, r := range ranges {
		if r.Matches(media) {
			return r.Q, r.Specificity(), true
		}
	}
	return 0, 0, false
}

// mediaType is a header's media type without its parameters, in lower
// case, or "".
func mediaType(h string) string {
	if strings.TrimSpace(h) == "" {
		return ""
	}
	if m, _, err := mime.ParseMediaType(h); err == nil {
		return m
	}
	m, _, _ := strings.Cut(h, ";")
	return strings.ToLower(strings.TrimSpace(m))
}

func takes(o Offer, ct string) bool {
	if ct == "" {
		return len(o.Accepts) == 0
	}
	for _, a := range o.Accepts {
		r := Range{Q: 1}
		var ok bool
		r.Type, r.Subtype, ok = strings.Cut(mediaType(a), "/")
		if ok && r.Matches(ct) {
			return true
		}
	}
	return false
}

func allAccepts(offers []Offer) []string {
	var out []string
	seen := map[string]bool{}
	for _, o := range offers {
		for _, a := range o.Accepts {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}

func requestNegotiated(offers []Offer) bool {
	return len(allAccepts(offers)) > 1 || len(allAccepts(offers)) == 1 && hasNoBody(offers)
}

func hasNoBody(offers []Offer) bool {
	for _, o := range offers {
		if len(o.Accepts) == 0 {
			return true
		}
	}
	return false
}
