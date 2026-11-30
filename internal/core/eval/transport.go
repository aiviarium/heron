package eval

import (
	"context"
	"errors"
	"strings"

	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// isOp reports whether a node is a call or a notification of a service,
// which a run sends through a binding, or an op of std/types@1, which has
// none.
func (m *Machine) isOp(n *resolve.Node) bool {
	if m.Types == nil {
		return false
	}
	k := m.Types.KindOf(n)
	return types.IsStd(k, "types", "types.call") || types.IsStd(k, "types", "types.notification") || types.IsStd(k, "types", "types.op")
}

// entryOf returns the binding and entry a node is, as notes_http.get_note,
// or nil.
func (m *Machine) entryOf(n *resolve.Node) (*bind.Binding, *bind.Entry) {
	if m.Types == nil || n.Shape != resolve.ShapeSet || n.Parent == nil || !bind.IsBinding(m.Types, n.Parent) {
		return nil, nil
	}
	b := m.bindings().Of(n.Parent)
	if b == nil {
		return nil, nil
	}
	for _, e := range b.Entries {
		if e.Name == n.Name && e.Call != nil {
			return b, e
		}
	}
	return nil, nil
}

func (m *Machine) bindings() *bind.Set {
	if m.binds == nil {
		m.binds = bind.All(m.Tree, m.Types)
	}
	return m.binds
}

// callOp calls a call or notification through the binding that exposes
// it: the one the script names, as notes_http.get_note, or else the one
// binding of the run that exposes it. None, or more than one, is an
// error, never a guess.
func (m *Machine) callOp(ctx context.Context, n *resolve.Node, args callArgs, at *frame) (Value, error) {
	var b *bind.Binding
	if eb, e := m.entryOf(n); e != nil {
		b, n = eb, e.Call
	}
	vars, err := m.bind(ctx, n, args, at)
	if err != nil {
		return nil, err
	}
	if m.evaluating > 0 {
		return nil, m.errorf(n.Decl, nil, "%s can't be called while the tree is evaluated", n.Path())
	}
	if b == nil {
		if b, err = m.bindingOf(n); err != nil {
			return nil, err
		}
	}
	tr, err := m.transportOf(n, b)
	if err != nil {
		return nil, err
	}
	impl := m.Registry.Transport(qualified(tr))
	if impl == nil {
		return nil, m.errorf(n.Decl, nil, "%s is sent through %s by transport %s, but nothing implements it", n.Path(), b.Name(), qualified(tr))
	}
	m.depth++
	out, err := impl.Send(context.WithValue(ctx, machineKey{}, m), qualified(b.Named()), qualified(n), Plain(vars))
	var v Value
	var th *registry.Thrown
	switch {
	case errors.As(err, &th):
		fields := map[string]Value{}
		for k, x := range th.Fields {
			fields[k] = FromPlain(x)
		}
		err = Thrown(th.Type, fields)
	case err == nil:
		v = FromPlain(out)
	}
	m.depth--
	m.event(Event{Kind: EventCall, Name: n.Path(), Args: vars, Value: v, Err: err})
	return v, err
}

// bindingOf finds the one binding of the run that exposes a call.
func (m *Machine) bindingOf(op *resolve.Node) (*bind.Binding, error) {
	for op.Origin != nil {
		op = op.Origin
	}
	var found []*bind.Binding
	for _, e := range m.bindings().EntriesOf(op) {
		found = append(found, e.Binding)
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, m.errorf(op.Decl, nil, "%s has no binding: bind its service with a transport package's binding kind, as http.binding", op.Path())
	}
	return nil, m.errorf(op.Decl, nil, "%s is exposed by several bindings (%s); name the one to call through, as %s.%s", op.Path(), strings.Join(bind.Names(found), ", "), bind.Names(found)[0], op.Name)
}

// transportOf finds the transport that carries a binding's calls: the one
// declared in the package of the binding's kind.
func (m *Machine) transportOf(op *resolve.Node, b *bind.Binding) (*resolve.Node, error) {
	pkg := b.Package
	for pkg != nil && !m.Types.IsPackage(pkg) {
		pkg = pkg.Parent
	}
	var found []*resolve.Node
	if pkg != nil {
		for _, c := range pkg.AllChildren() {
			if types.IsStd(m.Types.KindOf(c), "apis", "apis.transport") {
				found = append(found, c)
			}
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, m.errorf(op.Decl, nil, "%s is bound by %s, a %s, but package %s declares no transport", op.Path(), b.Name(), b.Kind, b.Transport)
	}
	var names []string
	for _, t := range found {
		names = append(names, qualified(t))
	}
	return nil, m.errorf(op.Decl, nil, "%s is bound by %s, but package %s declares several transports (%s); a run can't pick one", op.Path(), b.Name(), b.Transport, strings.Join(names, ", "))
}
