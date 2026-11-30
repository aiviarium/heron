package eval_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/eval"
	"github.com/aiviarium/heron/internal/core/registry"
)

const transportSrc = `import("std/schema@1", "std/types@2", "std/apis@2")

wire: package(version = "1.0") {
  carrier: apis.transport
  via: kind
  binding(service: Ref(types.service)): kind(entries_from = service) {
    accept(binding = types.call, kind = via)
  }
}

twin: package(version = "1.0") {
  left: apis.transport
  right: apis.transport
  via: kind
  binding(service: Ref(types.service)): kind(entries_from = service) {
    accept(binding = types.call, kind = via)
  }
}

ghost: package(version = "1.0") {
  phantom: apis.transport
  via: kind
  binding(service: Ref(types.service)): kind(entries_from = service) {
    accept(binding = types.call, kind = via)
  }
}

bare: package(version = "1.0") {
  via: kind
  binding(service: Ref(types.service)): kind(entries_from = service) {
    accept(binding = types.call, kind = via)
  }
}

stock: service {
  count(sku: String): call(Int)
  both(sku: String): call(Int)
  odd(sku: String): call(Int)
  haunted(sku: String): call(Int)
  plain(sku: String): call(Int)
}

stock_wire: wire.binding(stock) {
  count = via()
  both = via()
}

stock_wire2: wire.binding(stock) {
  both = via()
}

stock_twin: twin.binding(stock) {
  odd = via()
}

stock_ghost: ghost.binding(stock) {
  haunted = via()
}

stock_bare: bare.binding(stock) {
  plain = via()
}

look(sku: String): func(Int) do {
  return stock.count(sku = sku)
}

named(sku: String): func(Int) do {
  return stock_wire2.both(sku = sku)
}
`

func TestCallsGoThroughTheirBinding(t *testing.T) {
	r := registry.New()
	var sent []string
	if err := r.SetTransport(registry.Transport{Path: "wire.carrier", Send: func(ctx context.Context, binding, call string, req any) (any, error) {
		sku := req.(map[string]any)["sku"].(string)
		sent = append(sent, binding+" "+call+" "+sku)
		if sku == "gone" {
			return nil, &registry.Thrown{Type: "NotFound", Fields: map[string]any{"message": "no " + sku}}
		}
		return int64(len(sku)), nil
	}}); err != nil {
		t.Fatal(err)
	}
	h := load(t, transportSrc, r)
	want(t, h.mustCall("look", map[string]eval.Value{"sku": "kib-1"}), int64(5))
	want(t, h.mustCall("named", map[string]eval.Value{"sku": "ab"}), int64(2))
	want(t, sent, []string{"stock_wire stock.count kib-1", "stock_wire2 stock.both ab"})

	_, err := h.call("look", map[string]eval.Value{"sku": "gone"})
	var th *eval.Throw
	if !errors.As(err, &th) || th.Value.Type != "NotFound" {
		t.Errorf("a thrown error from the transport: %v", err)
	}

	for path, msg := range map[string]string{
		"stock.both":    "is exposed by several bindings (stock_wire, stock_wire2); name the one to call through, as stock_wire.both",
		"stock.odd":     "package twin declares several transports (twin.left, twin.right)",
		"stock.plain":   "is bound by stock_bare, a bare.binding, but package bare declares no transport",
		"stock.haunted": "is sent through stock_ghost by transport ghost.phantom, but nothing implements it",
	} {
		_, err := h.call(path, map[string]eval.Value{"sku": "x"})
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: want an error saying %q, got %v", path, msg, err)
		}
	}
	h2 := load(t, `import("std/types@2")
lone: service {
  count(sku: String): call(Int)
}
`, r)
	if _, err := h2.call("lone.count", map[string]eval.Value{"sku": "x"}); err == nil || !strings.Contains(err.Error(), "lone.count has no binding") {
		t.Errorf("an unbound call: %v", err)
	}
}
