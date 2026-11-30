package sparrowschema

// CBOR values as Sparrow allows them (core 3.1), encoded in Core
// Deterministic Encoding (RFC 8949, section 4.2.1; core 3.2): shortest
// heads, definite lengths, map keys sorted by the bytewise order of their
// encoded form. The decoder accepts any valid encoding of the same items.
//
// A value is one of:
//
//	nil                    null
//	bool                   false, true
//	uint64, uint, int, int64, uint32, int32
//	                       an integer; negative ones decode as int64
//	NegInt                 an integer below the int64 range
//	float64, float32       a float, written in the shortest exact width
//	string                 a text string
//	[]byte                 a byte string
//	[]any                  an array
//	map[string]any         a map with text keys
//	Map                    any other map, as ordered pairs
//	Tag                    a tagged value
//	Raw                    a value encoded already, written as it is

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"unicode/utf8"
)

// NegInt is the integer -1-N, for N above the int64 range; smaller
// negative integers are int64.
type NegInt uint64

// Pair is one entry of a Map.
type Pair struct {
	Key, Value any
}

// Map is a CBOR map whose keys aren't all text. Encoding sorts it.
type Map []Pair

// Tag is a tagged value, such as a timestamp (tag 1) or a UUID (tag 37).
type Tag struct {
	Number  uint64
	Content any
}

// Raw is a CBOR item encoded already. Encode writes it unchanged, so it
// must be canonical where canonical data is wanted.
type Raw []byte

const (
	majorUint   = 0
	majorNeg    = 1
	majorBytes  = 2
	majorText   = 3
	majorArray  = 4
	majorMap    = 5
	majorTag    = 6
	majorSimple = 7
)

func appendHead(b []byte, major byte, n uint64) []byte {
	m := major << 5
	switch {
	case n < 24:
		return append(b, m|byte(n))
	case n <= math.MaxUint8:
		return append(b, m|24, byte(n))
	case n <= math.MaxUint16:
		return binary.BigEndian.AppendUint16(append(b, m|25), uint16(n))
	case n <= math.MaxUint32:
		return binary.BigEndian.AppendUint32(append(b, m|26), uint32(n))
	}
	return binary.BigEndian.AppendUint64(append(b, m|27), n)
}

func appendUint(b []byte, n uint64) []byte { return appendHead(b, majorUint, n) }
func appendText(b []byte, s string) []byte {
	return append(appendHead(b, majorText, uint64(len(s))), s...)
}
func appendBytes(b []byte, p []byte) []byte {
	return append(appendHead(b, majorBytes, uint64(len(p))), p...)
}
func appendArrayHead(b []byte, n int) []byte { return appendHead(b, majorArray, uint64(n)) }
func appendMapHead(b []byte, n int) []byte   { return appendHead(b, majorMap, uint64(n)) }
func appendNull(b []byte) []byte             { return append(b, 0xf6) }

func appendInt(b []byte, n int64) []byte {
	if n >= 0 {
		return appendUint(b, uint64(n))
	}
	return appendHead(b, majorNeg, uint64(-1-n))
}

// appendFloat writes f in the shortest width that keeps it exact
// (RFC 8949, section 4.1); every NaN is written as the half 0x7e00.
func appendFloat(b []byte, f float64) []byte {
	if math.IsNaN(f) {
		return append(b, 0xf9, 0x7e, 0x00)
	}
	f32 := float32(f)
	if float64(f32) != f {
		return binary.BigEndian.AppendUint64(append(b, 0xfb), math.Float64bits(f))
	}
	if h, ok := halfOf(f32); ok {
		return binary.BigEndian.AppendUint16(append(b, 0xf9), h)
	}
	return binary.BigEndian.AppendUint32(append(b, 0xfa), math.Float32bits(f32))
}

// halfOf returns f as an IEEE 754 half, when the half holds it exactly.
func halfOf(f float32) (uint16, bool) {
	bits := math.Float32bits(f)
	sign := uint16(bits>>16) & 0x8000
	exp := int(bits>>23) & 0xff
	mant := bits & 0x7fffff
	switch {
	case exp == 0xff: // infinity; NaN is handled by the caller
		return sign | 0x7c00, mant == 0
	case exp == 0 && mant == 0:
		return sign, true
	case exp == 0:
		return 0, false // a float32 subnormal is too small for a half
	}
	e := exp - 127
	switch {
	case e >= -14 && e <= 15:
		if mant&0x1fff != 0 {
			return 0, false
		}
		return sign | uint16(e+15)<<10 | uint16(mant>>13), true
	case e >= -24 && e < -14:
		full := mant | 1<<23
		shift := uint(-1 - e)
		if full&(1<<shift-1) != 0 {
			return 0, false
		}
		return sign | uint16(full>>shift), true
	}
	return 0, false
}

// halfToFloat decodes an IEEE 754 half.
func halfToFloat(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp := int(h>>10) & 0x1f
	mant := float64(h & 0x3ff)
	switch exp {
	case 0:
		return sign * math.Ldexp(mant, -24)
	case 0x1f:
		if mant == 0 {
			return math.Inf(int(sign))
		}
		return math.NaN()
	}
	return sign * math.Ldexp(1024+mant, exp-25)
}

// Encode returns the Core Deterministic Encoding of a value.
func Encode(v any) ([]byte, error) { return AppendValue(nil, v) }

// AppendValue appends the Core Deterministic Encoding of a value to b.
func AppendValue(b []byte, v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return appendNull(b), nil
	case bool:
		if x {
			return append(b, 0xf5), nil
		}
		return append(b, 0xf4), nil
	case uint64:
		return appendUint(b, x), nil
	case uint:
		return appendUint(b, uint64(x)), nil
	case uint32:
		return appendUint(b, uint64(x)), nil
	case int:
		return appendInt(b, int64(x)), nil
	case int64:
		return appendInt(b, x), nil
	case int32:
		return appendInt(b, int64(x)), nil
	case NegInt:
		return appendHead(b, majorNeg, uint64(x)), nil
	case float64:
		return appendFloat(b, x), nil
	case float32:
		return appendFloat(b, float64(x)), nil
	case string:
		if !utf8.ValidString(x) {
			return b, fmt.Errorf("cbor: text string is not valid UTF-8")
		}
		return appendText(b, x), nil
	case []byte:
		return appendBytes(b, x), nil
	case Raw:
		return append(b, x...), nil
	case []any:
		b = appendArrayHead(b, len(x))
		var err error
		for _, e := range x {
			if b, err = AppendValue(b, e); err != nil {
				return b, err
			}
		}
		return b, nil
	case map[string]any:
		m := make(Map, 0, len(x))
		for k, e := range x {
			m = append(m, Pair{k, e})
		}
		return appendMap(b, m)
	case Map:
		return appendMap(b, x)
	case Tag:
		return AppendValue(appendHead(b, majorTag, x.Number), x.Content)
	}
	return b, fmt.Errorf("cbor: cannot encode a %T", v)
}

func appendMap(b []byte, m Map) ([]byte, error) {
	type entry struct{ k, v []byte }
	es := make([]entry, len(m))
	for i, p := range m {
		k, err := Encode(p.Key)
		if err != nil {
			return b, err
		}
		v, err := Encode(p.Value)
		if err != nil {
			return b, err
		}
		es[i] = entry{k, v}
	}
	sort.Slice(es, func(i, j int) bool { return bytes.Compare(es[i].k, es[j].k) < 0 })
	for i := 1; i < len(es); i++ {
		if bytes.Equal(es[i-1].k, es[i].k) {
			return b, fmt.Errorf("cbor: duplicate map key")
		}
	}
	b = appendMapHead(b, len(es))
	for _, e := range es {
		b = append(append(b, e.k...), e.v...)
	}
	return b, nil
}

// ContainsFloat reports whether a value holds a float anywhere, which
// canonical data must not (core 3.2).
func ContainsFloat(v any) bool {
	switch x := v.(type) {
	case float32, float64:
		return true
	case []any:
		for _, e := range x {
			if ContainsFloat(e) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if ContainsFloat(e) {
				return true
			}
		}
	case Map:
		for _, p := range x {
			if ContainsFloat(p.Key) || ContainsFloat(p.Value) {
				return true
			}
		}
	case Tag:
		return ContainsFloat(x.Content)
	case Raw:
		d, err := Decode(x)
		return err == nil && ContainsFloat(d)
	}
	return false
}

// MaxDepth is how deeply the decoder lets arrays, maps and tags nest.
const MaxDepth = 1024

// Decode decodes one CBOR item, which must be all of b. Text-keyed maps
// decode as map[string]any, other maps as Map.
func Decode(b []byte) (any, error) {
	d := &decoder{b: b}
	v, err := d.value(0)
	if err != nil {
		return nil, err
	}
	if d.i != len(b) {
		return nil, fmt.Errorf("cbor: %d bytes after the item", len(b)-d.i)
	}
	return v, nil
}

type decoder struct {
	b []byte
	i int
}

func (d *decoder) head() (byte, byte, uint64, error) {
	if d.i >= len(d.b) {
		return 0, 0, 0, fmt.Errorf("cbor: unexpected end")
	}
	ib := d.b[d.i]
	d.i++
	major, info := ib>>5, ib&0x1f
	var n int
	switch {
	case info < 24:
		return major, info, uint64(info), nil
	case info == 24:
		n = 1
	case info == 25:
		n = 2
	case info == 26:
		n = 4
	case info == 27:
		n = 8
	default:
		return 0, 0, 0, fmt.Errorf("cbor: indefinite lengths and reserved values are not allowed")
	}
	if d.i+n > len(d.b) {
		return 0, 0, 0, fmt.Errorf("cbor: unexpected end")
	}
	var x uint64
	for _, c := range d.b[d.i : d.i+n] {
		x = x<<8 | uint64(c)
	}
	d.i += n
	return major, info, x, nil
}

func (d *decoder) take(n uint64) ([]byte, error) {
	if n > uint64(len(d.b)-d.i) {
		return nil, fmt.Errorf("cbor: unexpected end")
	}
	p := d.b[d.i : d.i+int(n)]
	d.i += int(n)
	return p, nil
}

func (d *decoder) value(depth int) (any, error) {
	major, info, n, err := d.head()
	if err != nil {
		return nil, err
	}
	switch major {
	case majorUint:
		return n, nil
	case majorNeg:
		if n > math.MaxInt64 {
			return NegInt(n), nil
		}
		return -1 - int64(n), nil
	case majorBytes:
		p, err := d.take(n)
		return append([]byte{}, p...), err
	case majorText:
		p, err := d.take(n)
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(p) {
			return nil, fmt.Errorf("cbor: text string is not valid UTF-8")
		}
		return string(p), nil
	case majorArray, majorMap, majorTag:
		if depth >= MaxDepth {
			return nil, fmt.Errorf("cbor: nested deeper than %d", MaxDepth)
		}
	}
	switch major {
	case majorArray:
		if n > uint64(len(d.b)-d.i) {
			return nil, fmt.Errorf("cbor: unexpected end")
		}
		out := make([]any, 0, n)
		for range n {
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case majorMap:
		if n > uint64(len(d.b)-d.i)/2 {
			return nil, fmt.Errorf("cbor: unexpected end")
		}
		m := make(Map, 0, n)
		text := true
		seen := map[string]bool{}
		for range n {
			start := d.i
			k, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			kb := string(d.b[start:d.i])
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			ck, err := Encode(k)
			if err == nil {
				kb = string(ck)
			}
			if seen[kb] {
				return nil, fmt.Errorf("cbor: duplicate map key")
			}
			seen[kb] = true
			if _, ok := k.(string); !ok {
				text = false
			}
			m = append(m, Pair{k, v})
		}
		if !text {
			return m, nil
		}
		out := make(map[string]any, len(m))
		for _, p := range m {
			out[p.Key.(string)] = p.Value
		}
		return out, nil
	case majorTag:
		v, err := d.value(depth + 1)
		return Tag{n, v}, err
	}
	switch info {
	case 20:
		return false, nil
	case 21:
		return true, nil
	case 22:
		return nil, nil
	case 25:
		return halfToFloat(uint16(n)), nil
	case 26:
		return float64(math.Float32frombits(uint32(n))), nil
	case 27:
		return math.Float64frombits(n), nil
	}
	return nil, fmt.Errorf("cbor: simple value %d is not allowed", n)
}
