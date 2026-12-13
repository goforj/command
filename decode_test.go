package command

import (
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type namedString string
type namedBool bool
type namedInt int16
type recursiveSlice []recursiveSlice
type recursivePointer *recursivePointer
type textValue struct{ Text string }

// UnmarshalText supplies an observable custom decoder and failure case.
func (v *textValue) UnmarshalText(raw []byte) error {
	if string(raw) == "bad" {
		return errors.New("bad text")
	}
	v.Text = "text:" + string(raw)
	return nil
}

// TestDecodePrimitives checks widths, named types, decimal inputs, and last-value semantics.
func TestDecodePrimitives(t *testing.T) {
	cases := []struct {
		want any
		raw  string
	}{
		{"hello", "hello"}, {namedString("named"), "named"}, {namedBool(true), "yes"}, {namedInt(8), "08"},
		{int(-2), "-2"}, {int8(-128), "-128"}, {int16(-32768), "-32768"}, {int32(-2147483648), "-2147483648"}, {int64(-9223372036854775808), "-9223372036854775808"},
		{uint(8), "08"}, {uint8(255), "255"}, {uint16(65535), "65535"}, {uint32(4294967295), "4294967295"}, {uint64(18446744073709551615), "18446744073709551615"}, {uintptr(8), "8"},
		{float32(1.5), "1.5"}, {float64(2.5), "2.5"}, {complex64(1 + 2i), "1+2i"}, {complex128(3 + 4i), "3+4i"},
		{time.Second * 2, "2s"}, {time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02T03:04:05Z"},
		{url.URL{Scheme: "https", Host: "example.com", Path: "/path"}, "https://example.com/path"}, {textValue{Text: "text:ok"}, "ok"},
	}
	for _, tc := range cases {
		t.Run(reflect.TypeOf(tc.want).String(), func(t *testing.T) {
			got, err := decode(reflect.TypeOf(tc.want), []string{"ignored", tc.raw}, ',', false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Interface(), tc.want) {
				t.Fatalf("got %#v, want %#v", got.Interface(), tc.want)
			}
		})
	}
	for _, raw := range []string{"true", "TRUE", "yes", "YES", "1", "false", "FALSE", "no", "NO", "0"} {
		got, err := decode(reflect.TypeFor[bool](), []string{raw}, 0, false)
		if err != nil {
			t.Fatal(err)
		}
		want := strings.EqualFold(raw, "true") || strings.EqualFold(raw, "yes") || raw == "1"
		if got.Bool() != want {
			t.Fatalf("%q decoded to %v", raw, got.Bool())
		}
	}
}

// TestDecodePointersAndEmpty checks allocation and preserves absent values as zero.
func TestDecodePointersAndEmpty(t *testing.T) {
	got, err := decode(reflect.TypeFor[**int](), []string{"12"}, 0, false)
	if err != nil || **got.Interface().(**int) != 12 {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[int](), reflect.TypeFor[*int](), reflect.TypeFor[[]string](), reflect.TypeFor[map[string]int]()} {
		got, err := decode(typ, nil, ',', false)
		if err != nil || !got.IsZero() {
			t.Fatalf("%v: %v, %v", typ, got, err)
		}
	}
}

// TestDecodeCollections checks repeat values, escaping, duplicate keys, and collection pointers.
func TestDecodeCollections(t *testing.T) {
	cases := []struct {
		want   any
		values []string
		sep    rune
	}{
		{[]string{"a", "b,c", "d\\e", "trailing\\", "", "x"}, []string{`a,b\,c,d\\e,trailing\`, ",x"}, ','},
		{[]string{"a,b", "c"}, []string{"a,b", "c"}, 0},
		{[]string{"a", "b;c", "d"}, []string{`a;b\;c;d`}, ';'},
		{[]string{"a", "b"}, []string{"a界b"}, '界'},
		{[]int{1, 2, 3}, []string{"1,2", "3"}, ','},
		{map[string]string{"a=b": "x,y=z", "c": "last", "": ""}, []string{`a\=b=x\,y=z,c=first`, "c=last,="}, ','},
		{map[string]string{"a": "b,c"}, []string{"a=b,c"}, 0},
		{map[int]bool{1: true, 2: false}, []string{"1=yes,2=no"}, ','},
	}
	for _, tc := range cases {
		got, err := decode(reflect.TypeOf(tc.want), tc.values, tc.sep, false)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Interface(), tc.want) {
			t.Fatalf("got %#v, want %#v", got.Interface(), tc.want)
		}
	}
	got, err := decode(reflect.TypeFor[*[]int](), []string{"1,2"}, ',', false)
	if err != nil || !reflect.DeepEqual(*got.Interface().(*[]int), []int{1, 2}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

// TestDecodeErrors checks parse failures and unsupported container elements.
func TestDecodeErrors(t *testing.T) {
	cases := []struct {
		typ reflect.Type
		raw string
		sep rune
	}{
		{reflect.TypeFor[int8](), "128", 0}, {reflect.TypeFor[uint8](), "-1", 0},
		{reflect.TypeFor[float32](), "invalid", 0}, {reflect.TypeFor[complex64](), "invalid", 0},
		{reflect.TypeFor[bool](), "maybe", 0}, {reflect.TypeFor[time.Duration](), "invalid", 0},
		{reflect.TypeFor[time.Time](), "invalid", 0}, {reflect.TypeFor[url.URL](), "%", 0},
		{reflect.TypeFor[textValue](), "bad", 0}, {reflect.TypeFor[*int](), "bad", 0},
		{reflect.TypeFor[[]int](), "1,bad", ','}, {reflect.TypeFor[map[int]int](), "bad=1", ','},
		{reflect.TypeFor[map[int]int](), "1=bad", ','}, {reflect.TypeFor[map[string]int](), "missing", ','},
		{reflect.TypeFor[chan int](), "1", 0},
	}
	for _, tc := range cases {
		got, err := decode(tc.typ, []string{tc.raw}, tc.sep, false)
		if err == nil || got.IsValid() {
			t.Fatalf("%v %q: got %v, %v", tc.typ, tc.raw, got, err)
		}
	}
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[struct{}](), reflect.TypeFor[[]chan int](), reflect.TypeFor[map[struct{}]int](), reflect.TypeFor[map[string]chan int](), reflect.TypeFor[recursiveSlice](), reflect.TypeFor[recursivePointer]()} {
		if err := checkType(typ); err == nil {
			t.Fatalf("accepted %v", typ)
		}
	}
}

// TestDecodePaths checks strings, collection values, and preserved map keys.
func TestDecodePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	relative, err := filepath.Abs("relative")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, want string }{{"~/file", filepath.Join(home, "file")}, {"relative", relative}, {"-", "-"}, {home, home}} {
		got, err := decode(reflect.TypeFor[namedString](), []string{tc.raw}, 0, true)
		if err != nil || got.String() != tc.want {
			t.Fatalf("%q: %v %v", tc.raw, got, err)
		}
	}
	got, err := decode(reflect.TypeFor[map[string]string](), []string{"key=~/file"}, 0, true)
	if err != nil || !reflect.DeepEqual(got.Interface(), map[string]string{"key": filepath.Join(home, "file")}) {
		t.Fatalf("%v %v", got, err)
	}
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := decode(reflect.TypeFor[string](), []string{"~/file"}, 0, true); err == nil {
		t.Fatal("missing home accepted")
	}
}

// TestIsBool checks named and pointer booleans without looping on recursive types.
func TestIsBool(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[bool](), reflect.TypeFor[namedBool](), reflect.TypeFor[**bool]()} {
		if !isBool(typ) {
			t.Fatalf("rejected %v", typ)
		}
	}
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[int](), reflect.TypeFor[*int](), reflect.TypeFor[recursivePointer]()} {
		if isBool(typ) {
			t.Fatalf("accepted %v", typ)
		}
	}
}

// TestFormatValue checks readable defaults with stable map ordering.
func TestFormatValue(t *testing.T) {
	number := 12
	pointer := &number
	for _, tc := range []struct {
		value any
		want  string
	}{
		{nil, ""}, {(*int)(nil), ""}, {&pointer, "12"}, {namedBool(true), "true"}, {time.Second, "1s"},
		{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02T03:04:05Z"},
		{url.URL{Scheme: "https", Host: "example.com"}, "https://example.com"},
		{[]int{1, 2}, "1,2"}, {[2]string{"a", "b"}, "a,b"}, {map[string]int{"b": 2, "a": 1}, "a=1,b=2"},
	} {
		if got := formatValue(tc.value); got != tc.want {
			t.Fatalf("%#v: got %q, want %q", tc.value, got, tc.want)
		}
	}
}
