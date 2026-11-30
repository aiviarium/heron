package bind

import (
	"sort"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/httpneg"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// Route is an entry of an http.binding read as HTTP: its method and route,
// the media types it takes and answers with, its success status, where
// each parameter goes and where the result's members go.
type Route struct {
	Entry *Entry
	// Method is the method in upper case, as "GET"; Path the route as
	// written, without the base path, as "/notes/:id".
	Method, Path string
	// Base is the binding's base path, as "/v1".
	Base string
	// Produces are the media types it answers with: its `produces`, or the
	// binding's encodings' where it leaves it out; none for a call without
	// a result or a notification.
	Produces []string
	// Accepts are the media types its body may be written in: its
	// `accepts`, or the binding's encodings' where it leaves it out; none
	// when it has no body.
	Accepts []string
	// OwnProduces and OwnAccepts say whether the entry writes `produces`
	// and `accepts`. An entry without `produces` is its route's default,
	// answering `*/*` and requests without `Accept`.
	OwnProduces, OwnAccepts bool
	// Status is the success status: the entry's `status`, or 200, 204 for
	// a call without a result and 202 for a notification.
	Status int
	// Params are the call's parameters in order, each with its location.
	Params []RouteParam
	// Returns are the result's members the entry's `returns(…)` places, in
	// the order written.
	Returns []ResultPlace
	// Notification marks a route that answers a notification.
	Notification bool
}

// RouteParam is where a route sends one parameter.
type RouteParam struct {
	Name string
	// In is "path", "query", "header" or "body"; "" for a parameter
	// neither a placement nor the default places.
	In string
	// Header is the header's name, for one sent in a header.
	Header string
	// Placed says the entry places it, rather than the default.
	Placed bool
	// Type is the parameter's type as written; Decl the declaration it
	// names, or nil.
	Type string
	Decl *resolve.Node
	// Optional marks a parameter that may be left out.
	Optional bool
	// Site is its placement's site, or the entry's.
	Site resolve.Site
}

// ResultPlace is where `returns(…)` sends one member of the result.
type ResultPlace struct {
	Member string
	// In is "header" or "body", or the kind written for another.
	In     string
	Header string
	Site   resolve.Site
}

// Key is what makes two routes one negotiated route: the method and the
// full path, with each path parameter's name left out, since a request
// can't tell them apart.
func (r *Route) Key() string {
	var segs []string
	for _, s := range strings.Split(r.Base+r.Path, "/") {
		if strings.HasPrefix(s, ":") {
			s = ":"
		}
		segs = append(segs, s)
	}
	return r.Method + " " + strings.Join(segs, "/")
}

// Display is the route as a reader sees it, as "GET /v1/notes/:id".
func (r *Route) Display() string { return r.Method + " " + r.Base + r.Path }

// Body is the parameter the route sends as the body, or nil.
func (r *Route) Body() *RouteParam {
	for i := range r.Params {
		if r.Params[i].In == "body" {
			return &r.Params[i]
		}
	}
	return nil
}

// Param returns the route's parameter of a name, or nil.
func (r *Route) Param(name string) *RouteParam {
	for i := range r.Params {
		if r.Params[i].Name == name {
			return &r.Params[i]
		}
	}
	return nil
}

// ContentTypeParam is the parameter the call passes the request's
// Content-Type in, placed as header("Content-Type"), or nil.
func (r *Route) ContentTypeParam() *RouteParam {
	for i := range r.Params {
		if p := &r.Params[i]; p.In == "header" && strings.EqualFold(p.Header, "Content-Type") {
			return p
		}
	}
	return nil
}

// DefaultEncodings are the media types of a binding that leaves
// `encodings` out: JSON.
var DefaultEncodings = []string{"application/json"}

// Encodings are the media types of a binding's encodings, in order: the
// `media` of each encoding its `encodings` names, as application/json for
// json.codec.
func (b *Binding) Encodings(c *types.Checker) []string {
	e := b.Args.Named["encodings"]
	if e == nil {
		return DefaultEncodings
	}
	var out []string
	for _, x := range exprList(e) {
		t := project.RefTarget(c, x.Syntax(), b.Args.SiteOf(x))
		if t == nil {
			continue
		}
		if m := project.KindArg(c, t, "media"); m != nil {
			if v := Text(m); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// HTTPRoute reads an entry of an http.binding as a route, or nil when it
// isn't one or names no call.
func HTTPRoute(c *types.Checker, e *Entry) *Route {
	if e == nil || e.Call == nil || e.Binding == nil || e.Binding.Transport != "http" {
		return nil
	}
	r := &Route{Entry: e, Method: strings.ToUpper(e.Kind), Path: e.Args.String(0, "path"), Base: e.Binding.Args.String(-1, "base_path")}
	r.Notification = IsNotification(c, e.Call)
	hasResult := !r.Notification && project.KindArg(c, e.Call, "returns") != nil
	enc := e.Binding.Encodings(c)

	// Parameters: placed, then the route's :names, then the one record
	// left as the body.
	for _, p := range c.Params(e.Call) {
		rp := RouteParam{Name: p.Name, Type: p.TypeName(), Decl: p.TypeDecl(), Optional: p.Optional, Site: e.Site}
		if pl := e.Place[p.Name]; pl != nil {
			rp.In, rp.Placed, rp.Site = pl.Kind, true, pl.Site
			if pl.Kind == "header" {
				rp.Header = pl.Args.String(0, "name")
				if rp.Header == "" {
					rp.Header = p.Name
				}
			}
		} else if routeNames(r.Path, p.Name) {
			rp.In = "path"
		}
		r.Params = append(r.Params, rp)
	}
	if r.Body() == nil {
		var records []int
		for i, p := range r.Params {
			if p.In == "" && IsRecord(c, p.Decl) {
				records = append(records, i)
			}
		}
		if len(records) == 1 {
			r.Params[records[0]].In = "body"
		}
	}

	if v := e.Args.Named["produces"]; v != nil {
		r.OwnProduces = true
		if t := Text(v); t != "" {
			r.Produces = []string{t}
		}
	} else if hasResult {
		r.Produces = enc
	}
	if v := e.Args.Named["accepts"]; v != nil {
		r.OwnAccepts = true
		for _, x := range exprList(v) {
			if t := Text(x); t != "" {
				r.Accepts = append(r.Accepts, t)
			}
		}
	} else if r.Body() != nil {
		r.Accepts = enc
	}
	switch {
	case e.Args.Named["status"] != nil:
		r.Status, _ = strconv.Atoi(Text(e.Args.Named["status"]))
	case r.Notification:
		r.Status = 202
	case !hasResult:
		r.Status = 204
	default:
		r.Status = 200
	}
	for _, s := range e.Stmts {
		if s.Kind != "returns" {
			continue
		}
		for _, name := range sortedNamed(s.Args) {
			x := s.Args.Named[name]
			pl := readPlacement(x, s.Args.Site)
			rp := ResultPlace{Member: name, In: pl.Kind, Site: pl.Site}
			if pl.Kind == "header" {
				rp.Header = pl.Args.String(0, "name")
				if rp.Header == "" {
					rp.Header = name
				}
			}
			r.Returns = append(r.Returns, rp)
		}
	}
	return r
}

// sortedNamed are an argument list's names in the order written.
func sortedNamed(a Args) []string {
	var names []string
	for n := range a.Named {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		si, _ := a.Named[names[i]].Syntax().Span()
		sj, _ := a.Named[names[j]].Syntax().Span()
		return si < sj
	})
	return names
}

// IsRecord reports whether a declaration is a record or a union, a type
// that the HTTP binding's default sends as the body.
func IsRecord(c *types.Checker, d *resolve.Node) bool {
	if d == nil {
		return false
	}
	switch project.KindPath(c, d) {
	case "types.type", "types.union":
		return true
	}
	return false
}

// routeNames reports whether a route names a parameter, as /notes/:id
// names id.
func routeNames(route, name string) bool {
	for _, n := range RouteNames(route) {
		if n == name {
			return true
		}
	}
	return false
}

// RouteNames are the parameters a route names, as id for /notes/:id.
func RouteNames(route string) []string {
	var out []string
	for _, seg := range strings.Split(route, "/") {
		if n, ok := strings.CutPrefix(seg, ":"); ok && n != "" {
			out = append(out, n)
		}
	}
	return out
}

// NegotiatedRoute is the entries of one binding that share a method and
// route, chosen between by Content-Type and Accept.
type NegotiatedRoute struct {
	Key    string
	Routes []*Route
}

// Negotiated reports whether more than one entry shares the route.
func (g *NegotiatedRoute) Negotiated() bool { return len(g.Routes) > 1 }

// RequestTypes are the request media types of the group, in the order
// written, each once; "" stands for a request without a body.
func (g *NegotiatedRoute) RequestTypes() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range g.Routes {
		as := r.Accepts
		if len(as) == 0 {
			as = []string{""}
		}
		for _, a := range as {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// ResponseTypes are the response media types of the group, in the order
// written, each once.
func (g *NegotiatedRoute) ResponseTypes() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range g.Routes {
		for _, p := range r.Produces {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// Cell is the route that answers a request of one media type ("" for none)
// with a response of another, or nil.
func (g *NegotiatedRoute) Cell(request, response string) *Route {
	for _, r := range g.Routes {
		if !takes(r, request) {
			continue
		}
		for _, p := range r.Produces {
			if p == response {
				return r
			}
		}
	}
	return nil
}

// RequestNegotiated reports whether the group's entries differ in what
// they take, so Content-Type chooses between them.
func (g *NegotiatedRoute) RequestNegotiated() bool {
	return len(g.RequestTypes()) > 1
}

func takes(r *Route, ct string) bool {
	if ct == "" {
		return len(r.Accepts) == 0
	}
	for _, a := range r.Accepts {
		if a == ct {
			return true
		}
	}
	return false
}

// HTTPRoutes groups an http.binding's routes by method and route, in the
// order their first entries are written.
func (b *Binding) HTTPRoutes(c *types.Checker) []*NegotiatedRoute {
	if b.Transport != "http" {
		return nil
	}
	var out []*NegotiatedRoute
	by := map[string]*NegotiatedRoute{}
	for _, e := range b.Entries {
		r := HTTPRoute(c, e)
		if r == nil || r.Method == "" {
			continue
		}
		g := by[r.Key()]
		if g == nil {
			g = &NegotiatedRoute{Key: r.Key()}
			by[r.Key()] = g
			out = append(out, g)
		}
		g.Routes = append(g.Routes, r)
	}
	return out
}

// NegotiatedRouteOf is the group an entry's route belongs to, or nil.
func NegotiatedRouteOf(c *types.Checker, e *Entry) *NegotiatedRoute {
	if e == nil || e.Binding == nil {
		return nil
	}
	for _, g := range e.Binding.HTTPRoutes(c) {
		for _, r := range g.Routes {
			if r.Entry == e {
				return g
			}
		}
	}
	return nil
}

// Offers are the group's entries as the dispatch reads them, in order.
func (g *NegotiatedRoute) Offers() []httpneg.Offer {
	var out []httpneg.Offer
	for _, r := range g.Routes {
		out = append(out, httpneg.Offer{Accepts: r.Accepts, Produces: r.Produces, Default: !r.OwnProduces})
	}
	return out
}

// NegotiationHeaders are the Content-Type and Accept a call through the
// route sends, "" for one it leaves out: Accept names the entry's own
// `produces`, as text/markdown for render_report_markdown, so the
// negotiated route picks that entry; Content-Type is the first media type
// the entry accepts, unless the call passes it as a parameter placed in
// header("Content-Type"), which passed says it does.
func (r *Route) NegotiationHeaders(passed func(param string) bool) (contentType, accept string) {
	if r.OwnProduces && len(r.Produces) > 0 {
		accept = r.Produces[0]
	}
	if r.Body() == nil || len(r.Accepts) == 0 {
		return "", accept
	}
	if p := r.ContentTypeParam(); p != nil && passed != nil && passed(p.Name) {
		return "", accept
	}
	return r.Accepts[0], accept
}
