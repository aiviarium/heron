package docs

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/rpc"
	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
)

// The binding pages of the Reference: a page per Sparrow facet and
// interface, with every service, method, type and sigil by name and id,
// and a page per binding of another transport, with the calls it exposes.

// facetPage writes a Sparrow facet's or interface's page.
func (s *Site) facetPage(c *Ctx) error {
	n := c.Node
	f := s.sparrowFacetOf(n)
	c.W(`<section class="node facet-page" id="`, attr(Anchor(n)), `">`)
	c.Prose(n)
	if f == nil {
		c.W(`</section>`)
		return nil
	}
	copyBtn := func(v string) string {
		return `<button type="button" class="icon-btn copy" data-island="copy" data-copy="` + attr(v) + `" aria-label="` + attr(label("docs.action.copy")) + `">` + iconCopy + `</button>`
	}
	var facts []string
	fact := func(key, value string) {
		facts = append(facts, `<div class="fact"><dt>`+esc(label(key))+`</dt><dd>`+value+`</dd></div>`)
	}
	kind := "sparrow.facet"
	if f.Interface {
		kind = "sparrow.interface"
	}
	fact("docs.label.facet", `<code class="rpc-service">`+esc(f.Name)+`</code>`+copyBtn(f.Name)+` <span class="mark"><code>`+esc(kind)+`</code></span>`)
	if !f.Interface {
		fact("docs.label.facet_id", `<code>`+strconv.FormatUint(f.ID, 10)+`</code>`)
	}
	fact("docs.label.version", `<code>`+esc(f.Version)+`</code>`)
	cs := "snake"
	if f.Camel {
		cs = "camel"
	}
	fact("docs.label.case", `<code>`+cs+`</code>`)
	if f.Implements != nil {
		v := `<code>` + esc(f.Implements.Name) + `</code>`
		if in := f.Implements.Node(); in != nil {
			v = s.linkHTML(in, v, "")
		}
		fact("docs.label.implements", v)
	}
	if h := f.HashHex(); h != "" {
		key := "docs.label.facet_hash"
		if f.Interface {
			key = "docs.label.interface_hash"
		}
		fact(key, `<code class="rpc-hash">`+esc(h)+`</code>`+copyBtn(h))
	}
	if f.Released != nil {
		fact("docs.label.released", `<code>`+esc(f.Released.Version)+`</code>`)
	}
	if len(f.Retired) > 0 {
		var rs []string
		for _, r := range f.Retired {
			rs = append(rs, `<code>`+esc(r.Space.String())+` `+strconv.FormatUint(r.ID, 10)+`</code>`)
		}
		fact("docs.label.retired", strings.Join(rs, " "))
	}
	if len(f.Servers) > 0 {
		var us []string
		for _, u := range f.Servers {
			us = append(us, `<code>`+esc(u)+`</code>`)
		}
		fact("docs.label.servers", strings.Join(us, " "))
	}
	if f.Gateway != "" {
		fact("docs.label.gateway", `<code class="path">`+esc(f.Gateway)+`</code>`)
	}
	if a := annotationsHTML(f.Annotations); a != "" {
		fact("docs.label.annotations", a)
	}
	if a := annotationsHTML(f.MethodAnnotations); a != "" {
		fact("docs.label.method_annotations", a)
	}
	c.W(`<dl class="facts">`, strings.Join(facts, ""), `</dl>`)

	// Each service with its methods.
	for _, svc := range f.Services {
		id := Anchor(n) + ".service." + svc.Name
		title := label("docs.label.service") + " " + svc.Name
		c.Heading(c.Level+1, id, title, "")
		var sf []string
		sf = append(sf, `<div class="fact"><dt>`+esc(label("docs.label.service_id"))+`</dt><dd><code>`+strconv.FormatUint(svc.ID, 10)+`</code></dd></div>`)
		if svc.API != nil {
			sf = append(sf, `<div class="fact"><dt>`+esc(label("docs.label.contract"))+`</dt><dd>`+s.linkHTML(svc.API, esc(displayName(s, svc.API)), "")+`</dd></div>`)
		}
		if a := annotationsHTML(svc.Annotations); a != "" {
			sf = append(sf, `<div class="fact"><dt>`+esc(label("docs.label.annotations"))+`</dt><dd>`+a+`</dd></div>`)
		}
		if len(svc.Removed) > 0 {
			var rs []string
			for _, r := range svc.Removed {
				rs = append(rs, `<code>`+esc(r)+`</code>`)
			}
			sf = append(sf, `<div class="fact"><dt>`+esc(label("docs.label.removed"))+`</dt><dd>`+strings.Join(rs, " ")+`</dd></div>`)
		}
		c.W(`<dl class="facts">`, strings.Join(sf, ""), `</dl>`)
		var rows [][]string
		for _, m := range svc.Methods {
			name := `<code>` + esc(m.Name) + `</code>`
			if m.Op != nil {
				name = s.linkHTML(m.Op, name, "")
			}
			rows = append(rows, []string{
				`<code>` + strconv.FormatUint(m.ID, 10) + `</code>`,
				name,
				`<code>` + s.sparrowRefHTML(m.Input) + `</code>`,
				`<code>` + s.sparrowRefHTML(m.Output) + `</code>`,
				codes(methodFlags(m)),
				s.methodErrorsHTML(m),
			})
		}
		c.refTable([]string{label("docs.col.id"), label("docs.col.method"), label("docs.heading.input"), label("docs.heading.output"), label("docs.label.flags"), label("docs.heading.errors")}, rows)
	}

	// The types the facet reaches, by id.
	if len(f.Types) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".types", label("docs.nav.types"), "")
		var rows [][]string
		for _, t := range f.Types {
			name := `<code>` + esc(t.Name) + `</code>`
			switch {
			case t.Node != nil && s.own(t.Node):
				name = s.linkHTML(t.Node, name, "")
			case t.Method != nil && t.Method.Op != nil:
				name = s.linkHTML(t.Method.Op, name, "")
			}
			var marks []string
			if t.Sparse {
				marks = append(marks, "sparse")
			}
			if t.Error {
				marks = append(marks, "error")
			}
			if a := annotationsHTML(t.Annotations); a != "" {
				marks = append(marks, a)
			}
			rows = append(rows, []string{
				`<code>` + strconv.FormatUint(t.ID, 10) + `</code>`,
				name,
				`<code>` + esc(t.Kind.String()) + `</code>`,
				s.typeMembersHTML(t),
				strings.Join(marks, " "),
			})
		}
		cols := []string{label("docs.col.id"), label("docs.col.type"), label("docs.col.kind"), label("docs.col.members"), label("docs.label.flags")}
		marked := false
		for _, r := range rows {
			marked = marked || r[4] != ""
		}
		if !marked {
			cols = cols[:4]
			for i := range rows {
				rows[i] = rows[i][:4]
			}
		}
		c.refTable(cols, rows)
	}

	// The sigils: enum values, error codes and symbols.
	if len(f.Sigils) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".sigils", label("docs.heading.sigils"), "")
		var rows [][]string
		for _, sg := range f.Sigils {
			name := `<code>` + esc(sg.Name) + `</code>`
			switch {
			case sg.Error != nil && s.own(sg.Error):
				name = s.linkHTML(sg.Error, name, "")
			case sg.Node != nil && s.own(sg.Node):
				name = s.linkHTML(sg.Node, name, "")
			}
			rows = append(rows, []string{`<code>` + strconv.FormatUint(sg.ID, 10) + `</code>`, name, esc(sigilKind(sg.Kind))})
		}
		c.refTable([]string{label("docs.col.id"), label("docs.col.name"), label("docs.col.kind")}, rows)
	}

	// The errors its methods throw, each with its code or its sigil.
	if rows := s.facetErrorRows(f); len(rows) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".codes", label("docs.heading.codes"), "")
		c.refTable([]string{label("docs.col.error"), label("docs.col.code"), label("docs.label.error_detail")}, rows)
	}

	// The HTTP gateway: each method's call with curl.
	if f.Gateway != "" {
		var ex []string
		for _, svc := range f.Services {
			for _, m := range svc.Methods {
				if m.Op == nil || m.ByteStream || m.GatewayPath() == "" {
					continue
				}
				o := s.readOp(m.Op)
				e := o.skeletonExample(s)
				if len(o.examples) > 0 {
					e = &o.examples[0]
				}
				server := ""
				if len(f.Servers) > 0 {
					server = f.Servers[0]
				} else {
					server = s.serverOf(m.Op)
				}
				ex = append(ex, s.codeFrame("sh", svc.Name+"."+m.Name, highlightShell(gatewayCurl(m, o, e, server)), gatewayCurl(m, o, e, server)))
			}
		}
		if len(ex) > 0 {
			c.Heading(c.Level+1, Anchor(n)+".gateway", label("docs.heading.gateway"), "")
			c.W(strings.Join(ex, ""))
		}
	}
	c.W(`</section>`)
	return nil
}

// methodFlags are the flags a facet's method entry writes.
func methodFlags(m *rpc.SparrowMethod) []string {
	var out []string
	for _, x := range []struct {
		on   bool
		name string
	}{{m.Notification, "notification"}, {m.Idempotent, "idempotent"}, {m.Shared, "shared"}, {m.ByteStream, "byte_stream"}, {m.Unwrap, "unwrap"}} {
		if x.on {
			out = append(out, x.name)
		}
	}
	return out
}

// codes writes names as inline code, separated by spaces.
func codes(xs []string) string {
	var out []string
	for _, x := range xs {
		out = append(out, `<code>`+esc(x)+`</code>`)
	}
	return strings.Join(out, " ")
}

// methodErrorsHTML lists the errors a method throws, linked.
func (s *Site) methodErrorsHTML(m *rpc.SparrowMethod) string {
	var out []string
	for _, e := range m.Errors {
		t := `<code>` + esc(e.ID) + `</code>`
		if e.Node != nil {
			t = `<code>` + esc(e.Node.Name) + `</code>`
			if s.own(e.Node) {
				t = s.linkHTML(e.Node, t, "")
			}
		}
		out = append(out, t)
	}
	return strings.Join(out, ", ")
}

// facetErrorRows are the errors a facet's methods throw, once each: the
// error, its core code or its own sigil, and what it sends as details.
func (s *Site) facetErrorRows(f *rpc.SparrowFacet) [][]string {
	var rows [][]string
	seen := map[string]bool{}
	for _, svc := range f.Services {
		for _, m := range svc.Methods {
			for _, e := range m.Errors {
				key := e.ID
				if e.Node != nil {
					key = e.Node.Path()
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				name := `<code>` + esc(e.ID) + `</code>`
				if e.Node != nil {
					name = `<code>` + esc(e.Node.Name) + `</code>`
					if s.own(e.Node) {
						name = s.linkHTML(e.Node, name, "")
					}
				}
				code := ""
				switch {
				case e.SparrowSigil != nil:
					code = esc(label("docs.label.sigil")) + ` <code>` + strconv.FormatUint(e.SparrowSigil.ID, 10) + `</code>`
				case e.Sparrow != "":
					code = `<code>` + esc(e.Sparrow) + `</code>`
					if e.SparrowExplicit {
						code += ` <span class="mark">` + esc(label("docs.label.code_explicit")) + `</span>`
					} else {
						code += ` <span class="mark">` + esc(label("docs.label.code_derived")) + `</span>`
					}
				}
				details := ""
				if e.SparrowDetails != nil {
					details = `<code>` + s.sparrowRefHTML(*e.SparrowDetails) + `</code>`
					if e.SparrowDetailsMember != "" {
						details += ` <span class="mark">` + esc(label("docs.label.from_member", "member", e.SparrowDetailsMember)) + `</span>`
					}
				}
				rows = append(rows, []string{name, code, details})
			}
		}
	}
	return rows
}

// typeMembersHTML writes a facet type's members: a struct's fields and a
// union's variants by tag, tombstones and deprecated ones marked; an
// enum's values by sigil; an alias's target.
func (s *Site) typeMembersHTML(t *rpc.SparrowType) string {
	var out []string
	switch t.Kind {
	case schema.KindEnum:
		for _, v := range t.Values {
			out = append(out, `<code>`+strconv.FormatUint(v.ID, 10)+` `+esc(v.Name)+`</code>`)
		}
	case schema.KindAlias:
		return `<code>` + s.sparrowRefHTML(t.Target) + `</code>`
	default:
		for _, fd := range t.Fields {
			x := `<code>` + strconv.FormatUint(fd.Tag, 10) + ` ` + esc(fd.Name)
			if fd.Optional {
				x += "?"
			}
			x += `</code>`
			switch {
			case fd.Removed:
				x = `<del>` + x + `</del> <span class="mark">` + esc(label("docs.label.removed")) + `</span>`
			case fd.Deprecated:
				x += ` <span class="mark">` + esc(label("docs.label.deprecated")) + `</span>`
			}
			out = append(out, x)
		}
	}
	return strings.Join(out, ", ")
}

// sigilKind names a sigil's kind.
func sigilKind(k schema.SigilKind) string {
	switch k {
	case schema.SigilEnumValue:
		return label("docs.sigil.enum_value")
	case schema.SigilError:
		return label("docs.sigil.error")
	case schema.SigilSymbol:
		return label("docs.sigil.symbol")
	}
	return strconv.FormatUint(uint64(k), 10)
}

// annotationsHTML writes annotations as name = value, by name.
func annotationsHTML(a schema.Annotations) string {
	if len(a) == 0 {
		return ""
	}
	var keys []string
	for k := range a {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		v, _ := json.Marshal(jsonOf(a[k]))
		out = append(out, `<code>`+esc(k)+` = `+esc(string(v))+`</code>`)
	}
	return strings.Join(out, " ")
}

// refTable writes a table of the Reference: a header row and a row each.
func (c *Ctx) refTable(cols []string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	c.W(`<div class="table-wrap"><table class="fields ref-table"><thead><tr>`)
	for _, h := range cols {
		c.W(`<th>`, esc(h), `</th>`)
	}
	c.W(`</tr></thead><tbody>`)
	for _, r := range rows {
		c.W(`<tr>`)
		for _, cell := range r {
			c.W(`<td>`, cell, `</td>`)
		}
		c.W(`</tr>`)
	}
	c.W(`</tbody></table></div>`)
}

// bindingPage writes the page of a binding of another transport than
// Sparrow's: its kind, the service it binds, its statements and the calls
// it exposes, each as its entry writes it.
func (s *Site) bindingPage(c *Ctx) error {
	n := c.Node
	b := s.rpc().Bindings.Of(n)
	c.W(`<section class="node binding-page" id="`, attr(Anchor(n)), `">`)
	c.Prose(n)
	if b == nil {
		c.W(`</section>`)
		return nil
	}
	var facts []string
	facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.binding"))+`</dt><dd><code>`+esc(b.Kind)+`</code></dd></div>`)
	if b.Service != nil {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.contract"))+`</dt><dd>`+s.linkHTML(b.Service, esc(displayName(s, b.Service)), "")+`</dd></div>`)
	}
	if es := b.Encodings(s.Checker); len(es) > 0 {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.encoding"))+`</dt><dd>`+codes(es)+`</dd></div>`)
	}
	if us := b.Servers(); len(us) > 0 {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.servers"))+`</dt><dd>`+codes(us)+`</dd></div>`)
	}
	var ss []string
	for _, st := range b.Stmts {
		if st.Kind == "server" {
			continue
		}
		ss = append(ss, `<code>`+esc(stmtText(st))+`</code>`)
	}
	if len(ss) > 0 {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.statements"))+`</dt><dd>`+strings.Join(ss, ", ")+`</dd></div>`)
	}
	if len(b.Flags) > 0 {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.flags"))+`</dt><dd>`+codes(b.Flags)+`</dd></div>`)
	}
	c.W(`<dl class="facts">`, strings.Join(facts, ""), `</dl>`)
	var rows [][]string
	for _, e := range b.Entries {
		call := `<code>` + esc(e.Name) + `</code>`
		if e.Call != nil {
			call = s.linkHTML(e.Call, esc(displayName(s, e.Call)), "")
		}
		written := ""
		if e.Site.N != nil {
			written = `<code>` + esc(strings.Join(strings.Fields(e.Site.N.Text()), " ")) + `</code>`
		} else if e.Implicit {
			written = `<code>all_calls</code>`
		}
		rows = append(rows, []string{call, written})
	}
	if len(rows) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".calls", label("docs.heading.calls"), "")
		c.refTable([]string{label("docs.col.call"), label("docs.col.entry")}, rows)
	}
	c.W(`</section>`)
	return nil
}

// stmtText is a statement as written, on one line.
func stmtText(st *bind.Stmt) string {
	if st.Node == nil || st.Node.Decl.N == nil {
		return st.Kind
	}
	return strings.Join(strings.Fields(st.Node.Decl.N.Text()), " ")
}
