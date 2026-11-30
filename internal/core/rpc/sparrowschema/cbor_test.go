package sparrowschema

import (
	"encoding/hex"
	"math"
	"testing"
)

func TestEncodeDeterministic(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{uint64(0), "00"},
		{uint64(23), "17"},
		{uint64(24), "1818"},
		{uint64(1 << 16), "1a00010000"},
		{uint64(math.MaxUint64), "1bffffffffffffffff"},
		{int64(-1), "20"},
		{int64(-500), "3901f3"},
		{NegInt(math.MaxUint64), "3bffffffffffffffff"},
		{1.5, "f93e00"},
		{100000.0, "fa47c35000"},
		{1.1, "fb3ff199999999999a"},
		{math.Inf(1), "f97c00"},
		{math.NaN(), "f97e00"},
		{5.960464477539063e-8, "f90001"}, // the smallest half subnormal
		{"a", "6161"},
		{[]byte{1, 2}, "420102"},
		{[]any{uint64(1), nil, true}, "8301f6f5"},
		// Keys sorted by their encoded bytes: shorter first.
		{map[string]any{"bb": uint64(1), "a": uint64(2), "c": uint64(3)}, "a3616102616303626262" + "01"},
		{Map{{uint64(10), "x"}, {int64(-1), "y"}, {"a", "z"}}, "a30a61782061796161617a"},
		{Tag{TagTimestamp, uint64(1795737600)}, "c11a6b08c800"},
	}
	for _, c := range cases {
		got, err := Encode(c.v)
		if err != nil {
			t.Errorf("Encode(%v): %v", c.v, err)
			continue
		}
		if hex.EncodeToString(got) != c.want {
			t.Errorf("Encode(%v) = %x, want %s", c.v, got, c.want)
		}
	}
}

func TestDecodeRejects(t *testing.T) {
	for _, h := range []string{
		"9f01ff",         // an indefinite array
		"f7",             // undefined
		"a2616101616102", // a duplicate key
		"62ff00",         // invalid UTF-8
		"8201",           // too short
		"0000",           // bytes after the item
	} {
		b, _ := hex.DecodeString(h)
		if _, err := Decode(b); err == nil {
			t.Errorf("Decode(%s): want an error", h)
		}
	}
}

func TestDecodeAcceptsOtherEncodings(t *testing.T) {
	// A non-shortest integer and unsorted keys decode, and encode canonically.
	b, _ := hex.DecodeString("a2616219000161610f")
	v, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := Encode(v)
	if hex.EncodeToString(got) != "a261610f616201" {
		t.Errorf("got %x", got)
	}
}
