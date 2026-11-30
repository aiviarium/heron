package sparrowschema

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The vectors are the files of Sparrow's test-vectors/ folder at the commit
// testdata/sparrow.pin names, copied into testdata/sparrow-<short commit>/.

type vector map[string]json.RawMessage

func (v vector) str(k string) string {
	var s string
	_ = json.Unmarshal(v[k], &s)
	return s
}

func (v vector) value(t *testing.T, k string) any {
	t.Helper()
	x, err := typedJSON(v[k])
	if err != nil {
		t.Fatalf("%s: %v", k, err)
	}
	return x
}

func (v vector) hex(t *testing.T, k string) []byte {
	t.Helper()
	b, err := hex.DecodeString(v.str(k))
	if err != nil {
		t.Fatalf("%s: %v", k, err)
	}
	return b
}

func (v vector) bool(k string) bool {
	var b bool
	_ = json.Unmarshal(v[k], &b)
	return b
}

func pinnedDir(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "sparrow.pin"))
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(b))
	if len(f) != 2 || len(f[1]) != 40 {
		t.Fatalf("testdata/sparrow.pin: want %q, got %q", "<repository> <commit>", b)
	}
	return filepath.Join("testdata", "sparrow-"+f[1][:7])
}

func loadVectors(t *testing.T, file string) []vector {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(pinnedDir(t), file))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Vectors []vector }
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Vectors
}

// typedJSON reads the vectors' typed JSON (test-vectors/README.md) into a
// CBOR value.
func typedJSON(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return fromTyped(v)
}

func fromTyped(v any) (any, error) {
	switch x := v.(type) {
	case nil, bool, string:
		return x, nil
	case json.Number:
		return integer(string(x))
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			c, err := fromTyped(e)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	case map[string]any:
		if s, ok := x["$bytes"].(string); ok {
			return hex.DecodeString(s)
		}
		if s, ok := x["$int"].(string); ok {
			return integer(s)
		}
		if s, ok := x["$float"].(string); ok {
			switch s {
			case "NaN":
				return math.NaN(), nil
			case "-0":
				return math.Copysign(0, -1), nil
			}
			return strconv.ParseFloat(s, 64)
		}
		if n, ok := x["$tag"].(json.Number); ok {
			num, err := strconv.ParseUint(string(n), 10, 64)
			if err != nil {
				return nil, err
			}
			c, err := fromTyped(x["value"])
			return Tag{num, c}, err
		}
		if pairs, ok := x["$map"].([]any); ok {
			m := Map{}
			for _, p := range pairs {
				kv := p.([]any)
				k, err := fromTyped(kv[0])
				if err != nil {
					return nil, err
				}
				val, err := fromTyped(kv[1])
				if err != nil {
					return nil, err
				}
				m = append(m, Pair{k, val})
			}
			return m, nil
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			c, err := fromTyped(e)
			if err != nil {
				return nil, err
			}
			out[k] = c
		}
		return out, nil
	}
	return nil, fmt.Errorf("typed JSON: unexpected %T", v)
}

func integer(s string) (any, error) {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("not an integer: %s", s)
	}
	switch {
	case n.Sign() >= 0 && n.IsUint64():
		return n.Uint64(), nil
	case n.IsInt64():
		return n.Int64(), nil
	}
	m := new(big.Int).Sub(new(big.Int).Neg(n), big.NewInt(1))
	if !m.IsUint64() {
		return nil, fmt.Errorf("integer out of range: %s", s)
	}
	return NegInt(m.Uint64()), nil
}

func codeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func sameBytes(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Errorf("%s:\n got %x\nwant %x", what, got, want)
	}
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	b, err := Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func checkFacet(t *testing.T, v vector) *Facet {
	t.Helper()
	f, err := FacetFromValue(v.value(t, "input"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
	want := v.hex(t, "canonical_cbor")
	got, err := f.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "canonical facet", got, want)
	sameBytes(t, "the canonical value, encoded", mustEncode(t, v.value(t, "canonical")), want)
	in, err := f.HashInput()
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "facet hash input", in, v.hex(t, "hash_input_cbor"))
	h, _ := f.Hash()
	sameBytes(t, "facet hash", h, v.hex(t, "facet_hash"))
	// Decoding the canonical bytes and encoding them again changes nothing.
	d, err := DecodeFacet(want)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := d.Encode()
	sameBytes(t, "decoded and encoded again", again, want)
	return f
}

func checkInterface(t *testing.T, v vector) *Interface {
	t.Helper()
	i, err := InterfaceFromValue(v.value(t, "input"))
	if err != nil {
		t.Fatal(err)
	}
	err = i.Validate()
	if !v.bool("expected_valid") {
		if codeOf(err) != Code(v.str("expected_error")) {
			t.Errorf("Validate: got %v, want %s", err, v.str("expected_error"))
		}
		return nil
	}
	if err != nil {
		t.Errorf("Validate: %v", err)
	}
	want := v.hex(t, "canonical_cbor")
	got, err := i.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "canonical interface", got, want)
	sameBytes(t, "the canonical value, encoded", mustEncode(t, v.value(t, "canonical")), want)
	h, _ := i.Hash()
	sameBytes(t, "interface hash", h, v.hex(t, "hash"))
	return i
}

type facetHash struct {
	FacetID   uint64 `json:"facet_id"`
	FacetName string `json:"facet_name"`
	FacetHash string `json:"facet_hash"`
}

func checkFacetHashes(t *testing.T, s *Schema, raw json.RawMessage) {
	t.Helper()
	var want []facetHash
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	c := s.Canonical()
	if len(c.Facets) != len(want) {
		t.Fatalf("%d facets, want %d", len(c.Facets), len(want))
	}
	for i, w := range want {
		f := &c.Facets[i]
		h, _ := f.Hash()
		if f.ID != w.FacetID || f.Name != w.FacetName || hex.EncodeToString(h) != w.FacetHash {
			t.Errorf("facet %d: got %d %q %x, want %d %q %s", i, f.ID, f.Name, h, w.FacetID, w.FacetName, w.FacetHash)
		}
	}
}

func checkSchema(t *testing.T, v vector) *Schema {
	t.Helper()
	s, err := SchemaFromValue(v.value(t, "input"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
	want := v.hex(t, "canonical_cbor")
	got, err := s.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "canonical schema", got, want)
	sameBytes(t, "the canonical value, encoded", mustEncode(t, v.value(t, "canonical")), want)
	checkFacetHashes(t, s, v["facet_hashes"])
	in, _ := s.HashInput()
	sameBytes(t, "schema hash input", in, v.hex(t, "hash_input_cbor"))
	sameBytes(t, "the hash input value, encoded", mustEncode(t, v.value(t, "hash_input")), v.hex(t, "hash_input_cbor"))
	h, _ := s.Hash()
	sameBytes(t, "schema hash", h, v.hex(t, "hash"))
	// The canonical document, facet references and all, decodes to the
	// same schema.
	d, err := DecodeSchema(want)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := d.CanonicalBytes()
	sameBytes(t, "decoded and encoded again", again, want)
	return s
}

func TestSchemaVectors(t *testing.T) {
	vs := loadVectors(t, "schema.json")
	ifaces := map[string]*Interface{}
	states := map[string]*State{}
	seen := map[string]int{}
	for _, v := range vs {
		name, typ := v.str("name"), v.str("type")
		seen[typ]++
		t.Run(name, func(t *testing.T) {
			switch typ {
			case "facet":
				f := checkFacet(t, v)
				if name == "facet/sparrow-web" {
					sameBytes(t, "WebFacetHash", WebFacetHash(), v.hex(t, "facet_hash"))
					if ok, _ := IsWebFacet(f); !ok {
						t.Error("IsWebFacet: false")
					}
				}
			case "interface":
				if i := checkInterface(t, v); i != nil {
					ifaces[name] = i
				}
			case "conformance":
				i := ifaces[v.str("interface")]
				if i == nil {
					t.Fatalf("no interface %s", v.str("interface"))
				}
				f, err := FacetFromValue(v.value(t, "facet"))
				if err != nil {
					t.Fatal(err)
				}
				m := Conforms(f, i)
				if (m == nil) != v.bool("expected_conforms") {
					t.Fatalf("Conforms: %v, want conforms %v", m, v.bool("expected_conforms"))
				}
				var want []uint64
				_ = json.Unmarshal(v["first_mismatch"], &want)
				if m != nil && (len(want) != 2 || uint64(m.Space) != want[0] || m.ID != want[1]) {
					t.Errorf("first mismatch: got [%d, %d], want %v", m.Space, m.ID, want)
				}
			case "schema":
				s := checkSchema(t, v)
				st, err := NewState(s)
				if err != nil {
					t.Fatal(err)
				}
				states[name] = st
			case "schema_sent", "schema_invalid":
				s, err := SchemaFromValue(v.value(t, "input"))
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Validate(); codeOf(err) != Code(v.str("expected_error")) {
					t.Errorf("Validate: got %v, want %s", err, v.str("expected_error"))
				}
				if _, ok := v["hash_if_canonicalised"]; ok {
					h, _ := s.Hash()
					sameBytes(t, "hash once canonical", h, v.hex(t, "hash_if_canonicalised"))
					if err := s.ValidateWith(ValidateOptions{AllowUnsorted: true}); err != nil {
						t.Errorf("ValidateWith(AllowUnsorted): %v", err)
					}
				}
				if _, ok := v["facet_hash"]; ok {
					h, _ := s.Facet(WebFacetID).Hash()
					sameBytes(t, "facet 1 hash", h, v.hex(t, "facet_hash"))
				}
			case "facet_hash_invariance":
				a, err := SchemaFromValue(v.value(t, "schema_a"))
				if err != nil {
					t.Fatal(err)
				}
				b, err := SchemaFromValue(v.value(t, "schema_b"))
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range []*Schema{a, b} {
					h, _ := s.Canonical().Facets[0].Hash()
					sameBytes(t, "facet hash", h, v.hex(t, "facet_hash"))
				}
				ha, _ := a.Hash()
				hb, _ := b.Hash()
				sameBytes(t, "schema hash a", ha, v.hex(t, "schema_hash_a"))
				sameBytes(t, "schema hash b", hb, v.hex(t, "schema_hash_b"))
			case "delta":
				checkDelta(t, v, states)
			default:
				t.Fatalf("no test for vectors of type %q", typ)
			}
		})
	}
	for _, typ := range []string{"facet", "interface", "conformance", "schema", "delta"} {
		if seen[typ] == 0 {
			t.Errorf("no %s vectors", typ)
		}
	}
}

func checkDelta(t *testing.T, v vector, states map[string]*State) {
	from := states[v.str("from")]
	if from == nil {
		t.Fatalf("no state for %s", v.str("from"))
	}
	fh, _ := from.Hash()
	sameBytes(t, "from hash", fh, v.hex(t, "from_hash"))
	d, err := DeltaFromValue(from.Schema(), v.value(t, "delta"))
	if !v.bool("expected_valid") {
		if err == nil {
			_, err = from.Apply(d)
		}
		if codeOf(err) != Code(v.str("expected_error")) {
			t.Errorf("got %v, want %s (%s)", err, v.str("expected_error"), v.str("error_detail"))
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	var epoch uint64
	_ = json.Unmarshal(v["epoch"], &epoch)
	n, err := from.ApplyUpdate(epoch, v.hex(t, "hash"), d)
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := n.Schema().CanonicalBytes()
	sameBytes(t, "canonical schema after the delta", cb, v.hex(t, "canonical_cbor"))
	checkFacetHashes(t, n.Schema(), v["facet_hashes"])
	var removed []uint64
	_ = json.Unmarshal(v["removed_facet_ids_after"], &removed)
	if fmt.Sprint(n.RemovedFacetIDs()) != fmt.Sprint(append([]uint64{}, removed...)) {
		t.Errorf("removed facet ids: got %v, want %v", n.RemovedFacetIDs(), removed)
	}
	var upd struct {
		Message json.RawMessage
		CBOR    string
	}
	if err := json.Unmarshal(v["schema_update"], &upd); err != nil {
		t.Fatal(err)
	}
	msg, err := typedJSON(upd.Message)
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "SchemaUpdate", mustEncode(t, msg), mustHex(t, upd.CBOR))
	// The delta as heron writes it, with its own facet references, leads
	// to the same schema.
	enc, err := d.EncodeFor(from.Schema())
	if err != nil {
		t.Fatal(err)
	}
	d2, err := DecodeDelta(from.Schema(), enc)
	if err != nil {
		t.Fatal(err)
	}
	n2, err := from.ApplyUpdate(epoch, v.hex(t, "hash"), d2)
	if err != nil {
		t.Fatalf("the delta as heron encodes it: %v", err)
	}
	cb2, _ := n2.Schema().CanonicalBytes()
	sameBytes(t, "after heron's encoding of the delta", cb2, cb)
	states[v.str("name")] = n
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAdminVectors(t *testing.T) {
	var iface *Interface
	seen := map[string]int{}
	for _, v := range loadVectors(t, "admin.json") {
		name, typ := v.str("name"), v.str("type")
		seen[typ]++
		t.Run(name, func(t *testing.T) {
			switch typ {
			case "interface":
				iface = checkInterface(t, v)
			case "facet":
				f := checkFacet(t, v)
				if iface == nil {
					t.Fatal("no interface")
				}
				if m := Conforms(f, iface); (m == nil) != v.bool("expected_conforms") {
					t.Errorf("Conforms: %v, want conforms %v", m, v.bool("expected_conforms"))
				}
				if err := VerifyImplements(f, iface); err != nil {
					t.Errorf("VerifyImplements: %v", err)
				}
			case "admin_value":
				sameBytes(t, "value", mustEncode(t, v.value(t, "value")), v.hex(t, "cbor"))
				d, err := Decode(v.hex(t, "cbor"))
				if err != nil {
					t.Fatal(err)
				}
				sameBytes(t, "decoded and encoded again", mustEncode(t, d), v.hex(t, "cbor"))
			case "message":
				sameBytes(t, "message", mustEncode(t, v.value(t, "message")), v.hex(t, "cbor"))
			default:
				t.Fatalf("no test for vectors of type %q", typ)
			}
		})
	}
	if seen["interface"] != 1 || seen["facet"] != 1 {
		t.Errorf("want one interface and one facet vector, got %v", seen)
	}
}

func TestStatusVectors(t *testing.T) {
	type entry struct {
		Status        uint64  `json:"status"`
		Name          string  `json:"name"`
		WebSocket     uint64  `json:"websocket_close_code"`
		WTSession     *uint64 `json:"webtransport_session_close_code"`
		WTStreamReset *uint64 `json:"webtransport_stream_reset_code"`
	}
	for _, v := range loadVectors(t, "status.json") {
		var es []entry
		_ = json.Unmarshal(v["entries"], &es)
		switch v.str("type") {
		case "status_table":
			if len(es) != len(StatusCodes) {
				t.Fatalf("%d codes, the vectors have %d", len(StatusCodes), len(es))
			}
			for i, e := range es {
				c := StatusCodes[i]
				if c.Code != e.Status || c.Name != e.Name {
					t.Errorf("code %d: got %d %s, want %d %s", i, c.Code, c.Name, e.Status, e.Name)
				}
				if WebSocketCloseCode(c.Code) != e.WebSocket {
					t.Errorf("%s: WebSocket close code %d, want %d", c.Name, WebSocketCloseCode(c.Code), e.WebSocket)
				}
				if e.WTSession == nil || *e.WTSession != c.Code || e.WTStreamReset == nil || *e.WTStreamReset != c.Code {
					t.Errorf("%s: WebTransport codes differ from the status code", c.Name)
				}
			}
			var ws, wt int
			_ = json.Unmarshal(v["websocket_reason_max_bytes"], &ws)
			_ = json.Unmarshal(v["webtransport_reason_max_bytes"], &wt)
			if ws != WebSocketReasonMaxBytes || wt != WebTransportReasonMaxBytes {
				t.Errorf("reason limits %d and %d, want %d and %d", WebSocketReasonMaxBytes, WebTransportReasonMaxBytes, ws, wt)
			}
		case "status_reserved":
			if len(es) == 0 || es[0].Status != FirstReservedStatus || es[len(es)-1].Status != LastReservedStatus {
				t.Errorf("reserved codes: want %d to %d", FirstReservedStatus, LastReservedStatus)
			}
			for _, e := range es {
				if WebSocketCloseCode(e.Status) != e.WebSocket {
					t.Errorf("reserved %d: WebSocket close code %d, want %d", e.Status, WebSocketCloseCode(e.Status), e.WebSocket)
				}
			}
		}
	}
}
