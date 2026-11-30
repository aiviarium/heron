package bind

import (
	"fmt"
	"strings"

	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// checkHTTP reports what's wrong with an http.binding's entries: a
// parameter nothing places, a route and parameters that disagree,
// `accepts` without a body, a `returns(…)` that doesn't fit the result,
// and the rules of negotiated routes.
func checkHTTP(c *types.Checker, b *Binding, errorf reporter) {
	for _, g := range b.HTTPRoutes(c) {
		for _, r := range g.Routes {
			checkRoute(c, r, errorf)
		}
		if g.Negotiated() {
			checkNegotiated(g, errorf)
		}
	}
}

func routeSite(r *Route) resolve.Site {
	if p := r.Entry.Args.Get(0, "path"); p != nil {
		return r.Entry.Args.SiteOf(p)
	}
	return r.Entry.Site
}

func checkRoute(c *types.Checker, r *Route, errorf reporter) {
	e := r.Entry
	call := e.Name
	for _, n := range RouteNames(r.Path) {
		if r.Param(n) == nil {
			errorf(routeSite(r), "binding", "the route of %s names :%s, which isn't a parameter of the call", call, n)
		}
	}
	var body []string
	for _, p := range r.Params {
		switch p.In {
		case "":
			errorf(e.Site, "binding", "%s binds %s nowhere: place it with path(), query(), header() or body()", call, p.Name)
		case "path":
			if !routeNames(r.Path, p.Name) {
				errorf(p.Site, "binding", "%s places %s in the path, and its route doesn't name :%s", call, p.Name, p.Name)
			}
		case "body":
			body = append(body, p.Name)
		}
	}
	if len(body) > 1 {
		errorf(e.Site, "binding", "%s sends %s as the body: a request has one body, so place the others with query() or header()", call, strings.Join(body, " and "))
	}
	if r.OwnAccepts && r.Body() == nil {
		errorf(e.Args.SiteOf(e.Args.Named["accepts"]), "binding", "%s has accepts, and its call sends no body: accepts names the media types of a body", call)
	}
	if v := e.Args.Named["status"]; v != nil && (r.Status < 100 || r.Status > 599) {
		errorf(e.Args.SiteOf(v), "binding", "%s isn't an HTTP status: write one from 100 to 599", Text(v))
	}
	checkReturns(c, r, errorf)
}

// checkReturns holds `returns(…)` to the call's result: each name is a
// member of it, placed in a header or the body, and one at most in the
// body.
func checkReturns(c *types.Checker, r *Route, errorf reporter) {
	if len(r.Returns) == 0 {
		return
	}
	call := r.Entry.Name
	var result *resolve.Node
	if x := project.KindArg(c, r.Entry.Call, "returns"); x != nil {
		result = project.RefTarget(c, x.Syntax(), r.Entry.Call.Decl)
	}
	if result == nil || !IsRecord(c, result) || project.KindPath(c, result) != "types.type" {
		for _, s := range r.Entry.Stmts {
			if s.Kind == "returns" {
				errorf(s.Site(), "binding", "%s doesn't return a record, so returns(…) has no members to place", call)
			}
		}
		return
	}
	members := map[string]bool{}
	for _, ch := range result.Children {
		if ch.Name != "" {
			members[ch.Name] = true
		}
	}
	var body []string
	for _, p := range r.Returns {
		if !members[p.Member] {
			errorf(p.Site, "binding", "%s isn't a member of %s, the result of %s", p.Member, result.Name, call)
		}
		switch p.In {
		case "header":
		case "body":
			body = append(body, p.Member)
		default:
			errorf(p.Site, "binding", "returns(…) places %s with %s: a result's member goes in a header() or the body()", p.Member, p.In)
		}
	}
	if len(body) > 1 {
		errorf(r.Returns[0].Site, "binding", "returns(…) of %s places %s in the body: a response has one body", call, strings.Join(body, " and "))
	}
}

// checkNegotiated holds the entries of one negotiated route to its rules:
// they differ in accepts or produces, no two match the same Content-Type
// and Accept, one default per request media type, and the same request
// apart from the body.
func checkNegotiated(g *NegotiatedRoute, errorf reporter) {
	first := g.Routes[0]
	for i, r := range g.Routes {
		if i > 0 {
			if d := requestDiff(first, r); d != "" {
				errorf(routeSite(r), "negotiation", "the calls of %s take different requests: %s; only the body may differ", first.Display(), d)
			}
		}
		for _, o := range g.Routes[:i] {
			if !o.OwnAccepts && !o.OwnProduces && !r.OwnAccepts && !r.OwnProduces {
				errorf(routeSite(r), "negotiation", "%s and %s are both %s: give one of them accepts or produces to negotiate between them", o.Entry.Name, r.Entry.Name, r.Display())
				continue
			}
			ct, shared := sharedRequest(o, r)
			if !shared {
				continue
			}
			if p := sharedResponse(o, r); p != "" {
				errorf(routeSite(r), "negotiation", "two entries on %s take %s and answer %s: %s and %s", r.Display(), requestText(ct), p, o.Entry.Name, r.Entry.Name)
				continue
			}
			if !o.OwnProduces && !r.OwnProduces {
				errorf(routeSite(r), "negotiation", "%s and %s on %s both take %s and leave produces out: one entry per request media type answers */* and requests without Accept", o.Entry.Name, r.Entry.Name, r.Display(), requestText(ct))
			}
		}
	}
}

func requestText(ct string) string {
	if ct == "" {
		return "a request without a body"
	}
	return ct
}

// sharedRequest is a request media type both routes take ("" for none
// when neither has a body).
func sharedRequest(a, b *Route) (string, bool) {
	if len(a.Accepts) == 0 && len(b.Accepts) == 0 {
		return "", true
	}
	for _, x := range a.Accepts {
		for _, y := range b.Accepts {
			if strings.EqualFold(x, y) {
				return x, true
			}
		}
	}
	return "", false
}

func sharedResponse(a, b *Route) string {
	for _, x := range a.Produces {
		for _, y := range b.Produces {
			if strings.EqualFold(x, y) {
				return x
			}
		}
	}
	return ""
}

// requestDiff says how two routes' requests differ apart from the body,
// or "".
func requestDiff(a, b *Route) string {
	sig := func(r *Route) map[string]RouteParam {
		out := map[string]RouteParam{}
		for _, p := range r.Params {
			if p.In != "body" && p.In != "" {
				out[p.Name] = p
			}
		}
		return out
	}
	sa, sb := sig(a), sig(b)
	for _, p := range b.Params {
		x, ok := sb[p.Name]
		if !ok {
			continue
		}
		y, ok := sa[p.Name]
		switch {
		case !ok:
			return fmt.Sprintf("%s takes %s, and %s doesn't", b.Entry.Name, p.Name, a.Entry.Name)
		case x.In != y.In || !strings.EqualFold(x.Header, y.Header):
			return fmt.Sprintf("%s sends %s %s, and %s %s", b.Entry.Name, p.Name, where(x), a.Entry.Name, where(y))
		case x.Type != y.Type:
			return fmt.Sprintf("%s takes %s as %s, and %s as %s", b.Entry.Name, p.Name, x.Type, a.Entry.Name, y.Type)
		}
	}
	for _, p := range a.Params {
		if _, ok := sa[p.Name]; ok {
			if _, ok := sb[p.Name]; !ok {
				return fmt.Sprintf("%s takes %s, and %s doesn't", a.Entry.Name, p.Name, b.Entry.Name)
			}
		}
	}
	return ""
}

func where(p RouteParam) string {
	switch p.In {
	case "header":
		return "in the header " + p.Header
	case "path":
		return "in the path"
	case "query":
		return "in the query"
	}
	return "as " + p.In
}
