package command

import (
	"encoding"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
	durationType        = reflect.TypeFor[time.Duration]()
	timeType            = reflect.TypeFor[time.Time]()
	urlType             = reflect.TypeFor[url.URL]()
)

// checkType rejects types that cannot be populated from command line text.
func checkType(t reflect.Type) error {
	return checkTypeSeen(t, make(map[reflect.Type]bool))
}

// checkTypeSeen detects recursive containers before following their elements.
func checkTypeSeen(t reflect.Type, seen map[reflect.Type]bool) error {
	if t == nil {
		return fmt.Errorf("unsupported nil type")
	}
	if seen[t] {
		return fmt.Errorf("recursive type %s", t)
	}
	if t == timeType || t == urlType || reflect.PointerTo(t).Implements(textUnmarshalerType) {
		return nil
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return checkTypeSeen(t.Elem(), seen)
	case reflect.Map:
		if err := checkTypeSeen(t.Key(), seen); err != nil {
			return err
		}
		return checkTypeSeen(t.Elem(), seen)
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return nil
	default:
		return fmt.Errorf("unsupported type %s", t)
	}
}

// decode constructs a value without changing the destination when parsing fails.
func decode(t reflect.Type, values []string, sep rune, path bool) (reflect.Value, error) {
	if err := checkType(t); err != nil {
		return reflect.Value{}, err
	}
	return decodeValues(t, values, sep, path)
}

// decodeValues keeps repeated collection inputs while scalar inputs use the last value.
func decodeValues(t reflect.Type, values []string, sep rune, path bool) (reflect.Value, error) {
	v := reflect.New(t).Elem()
	if len(values) == 0 {
		return v, nil
	}
	if t.Kind() == reflect.Pointer {
		value, err := decodeValues(t.Elem(), values, sep, path)
		if err != nil {
			return reflect.Value{}, err
		}
		v.Set(reflect.New(t.Elem()))
		v.Elem().Set(value)
		return v, nil
	}
	if t == timeType || t == urlType || v.Addr().Type().Implements(textUnmarshalerType) {
		return decodeScalar(t, values[len(values)-1], path)
	}
	switch t.Kind() {
	case reflect.Slice:
		v.Set(reflect.MakeSlice(t, 0, len(values)))
		for _, raw := range values {
			for _, part := range splitEscaped(raw, sep) {
				value, err := decodeValues(t.Elem(), []string{unescapeValue(part, sep)}, 0, path)
				if err != nil {
					return reflect.Value{}, err
				}
				v.Set(reflect.Append(v, value))
			}
		}
		return v, nil
	case reflect.Map:
		v.Set(reflect.MakeMap(t))
		for _, raw := range values {
			for _, part := range splitEscaped(raw, sep) {
				pair := splitEscaped(part, '=')
				if len(pair) < 2 {
					return reflect.Value{}, fmt.Errorf("expected key=value, got %q", part)
				}
				key, err := decodeValues(t.Key(), []string{unescapeValue(pair[0], sep)}, 0, false)
				if err != nil {
					return reflect.Value{}, fmt.Errorf("map key: %w", err)
				}
				value, err := decodeValues(t.Elem(), []string{unescapeValue(strings.Join(pair[1:], "="), sep)}, 0, path)
				if err != nil {
					return reflect.Value{}, fmt.Errorf("map value: %w", err)
				}
				v.SetMapIndex(key, value)
			}
		}
		return v, nil
	default:
		return decodeScalar(t, values[len(values)-1], path)
	}
}

// decodeBool accepts the same values for named and built-in booleans.
func decodeBool(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "true", "yes", "1":
		return true, nil
	case "false", "no", "0":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", raw)
	}
}

// decodeScalar honors custom text decoding before interpreting primitive kinds.
func decodeScalar(t reflect.Type, raw string, path bool) (reflect.Value, error) {
	v := reflect.New(t).Elem()
	var err error
	switch {
	case t == durationType:
		var value time.Duration
		value, err = time.ParseDuration(raw)
		v.SetInt(int64(value))
	case t == urlType:
		var value *url.URL
		value, err = url.Parse(raw)
		if err == nil {
			v.Set(reflect.ValueOf(*value))
		}
	case v.Addr().Type().Implements(textUnmarshalerType):
		err = v.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(raw))
	default:
		switch t.Kind() {
		case reflect.String:
			if path && raw != "-" {
				if strings.HasPrefix(raw, "~/") {
					var home string
					home, err = os.UserHomeDir()
					if err == nil {
						raw = filepath.Join(home, raw[2:])
					}
				}
				if err == nil {
					raw, err = filepath.Abs(raw)
				}
			}
			v.SetString(raw)
		case reflect.Bool:
			var flag bool
			flag, err = decodeBool(raw)
			v.SetBool(flag)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			var value int64
			value, err = strconv.ParseInt(raw, 10, t.Bits())
			v.SetInt(value)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			var value uint64
			value, err = strconv.ParseUint(raw, 10, t.Bits())
			v.SetUint(value)
		case reflect.Float32, reflect.Float64:
			var value float64
			value, err = strconv.ParseFloat(raw, t.Bits())
			v.SetFloat(value)
		case reflect.Complex64, reflect.Complex128:
			var value complex128
			value, err = strconv.ParseComplex(raw, t.Bits())
			v.SetComplex(value)
		}
	}
	if err != nil {
		return reflect.Value{}, fmt.Errorf("decode %q as %s: %w", raw, t, err)
	}
	return v, nil
}

// splitEscaped preserves escapes until collection and map boundaries are identified.
func splitEscaped(raw string, sep rune) []string {
	if sep == 0 {
		return []string{raw}
	}
	var parts []string
	start, escaped := 0, false
	for index, char := range raw {
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if char == sep {
			parts = append(parts, raw[start:index])
			start = index + len(string(char))
		}
	}
	return append(parts, raw[start:])
}

// unescapeValue removes only escapes meaningful to collection syntax.
func unescapeValue(raw string, sep rune) string {
	var result strings.Builder
	chars := []rune(raw)
	for i := 0; i < len(chars); i++ {
		if chars[i] == '\\' && i+1 < len(chars) && (chars[i+1] == sep || chars[i+1] == '=' || chars[i+1] == '\\') {
			i++
		}
		result.WriteRune(chars[i])
	}
	return result.String()
}

// isBool recognizes pointer and named boolean fields for implicit flag values.
func isBool(t reflect.Type) bool {
	seen := make(map[reflect.Type]bool)
	for t != nil && t.Kind() == reflect.Pointer {
		if seen[t] {
			return false
		}
		seen[t] = true
		t = t.Elem()
	}
	return t != nil && t.Kind() == reflect.Bool
}

// formatValue renders defaults consistently, including pointers and map order.
func formatValue(v any) string {
	if v == nil {
		return ""
	}
	value := reflect.ValueOf(v)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Type() == timeType {
		return value.Interface().(time.Time).Format(time.RFC3339)
	}
	if value.Type() == urlType {
		u := value.Interface().(url.URL)
		return u.String()
	}
	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		parts := make([]string, value.Len())
		for i := range parts {
			parts[i] = formatValue(value.Index(i).Interface())
		}
		return strings.Join(parts, ",")
	case reflect.Map:
		parts := make([]string, 0, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			parts = append(parts, formatValue(iter.Key().Interface())+"="+formatValue(iter.Value().Interface()))
		}
		sort.Strings(parts)
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(value.Interface())
	}
}
