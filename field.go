package command

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Field keeps defaults, custom decoders, and validation tied to the destination type.
type Field[T any] struct {
	b        *binding
	target   *T
	fallback func() T
	parse    func(string) (T, error)
	checks   []func(T) error
}

type binding struct {
	valid func() bool
	Input
	target                               any
	typ                                  reflect.Type
	arg, path, counter, negative, custom bool
	sep                                  rune
	prepare                              func([]string, Source) (func(), error)
	complete                             func(context.Context) []string
}

// Flag exposes a field as a named option.
func (c *Command) Flag[T any](target *T) *Field[T] { return bind(c, target, false) }

// Arg declares a required positional input. Optional and Default allow omission.
func (c *Command) Arg[T any](target *T) *Field[T] { return bind(c, target, true) }

// bind resolves real field identity before type erasure for the scanner.
func bind[T any](c *Command, target *T, arg bool) *Field[T] {
	t := reflect.TypeFor[T]()
	name, ok := c.fields[target]
	if !ok {
		c.fail("input must point to an exported, nonzero-sized field of %T", c.owner)
	}
	b := &binding{
		target: target, typ: t, arg: arg, sep: ',',
		Input: Input{
			Name: name, Required: arg, Bool: isBool(t),
			Variadic: t.Kind() == reflect.Slice || t.Kind() == reflect.Map,
		},
	}
	if t.Kind() == reflect.Map {
		b.sep = ';'
	}
	f := &Field[T]{b: b, target: target}
	b.prepare = f.prepare
	b.valid = func() bool {
		return (!b.HasDefault || f.fallback != nil) && (!b.custom || f.parse != nil) && !slices.ContainsFunc(f.checks, func(fn func(T) error) bool { return fn == nil })
	}
	c.inputs = append(c.inputs, b)
	return f
}

// Name overrides the inferred spelling for stable public flags.
func (f *Field[T]) Name(name string) *Field[T] { f.b.Name = name; return f }

// Short adds a single-letter spelling.
func (f *Field[T]) Short(ch rune) *Field[T] { f.b.Short = ch; return f }

// Alias adds alternate flag names.
func (f *Field[T]) Alias(names ...string) *Field[T] {
	f.b.Aliases = append(f.b.Aliases, names...)
	return f
}

// Help describes the input in usage output.
func (f *Field[T]) Help(text string) *Field[T] { f.b.Help = text; return f }

// Placeholder gives the expected value a readable name.
func (f *Field[T]) Placeholder(text string) *Field[T] { f.b.Placeholder = text; return f }

// Env reads a fallback from the named variable, including an explicitly empty value.
func (f *Field[T]) Env(name string) *Field[T] { f.b.Env = name; return f }

// Hidden omits the input from help and completion.
func (f *Field[T]) Hidden() *Field[T] { f.b.Hidden = true; return f }

// Sensitive suppresses values in diagnostics, help and completion.
func (f *Field[T]) Sensitive() *Field[T] { f.b.Sensitive = true; return f }

// Deprecated adds migration guidance.
func (f *Field[T]) Deprecated(text string) *Field[T] { f.b.Deprecated = text; return f }

// Required rejects an omitted input.
func (f *Field[T]) Required() *Field[T] { f.b.Required = true; return f }

// Optional lets positional arguments be omitted.
func (f *Field[T]) Optional() *Field[T] { f.b.Required = false; return f }

// Default supplies a typed fallback when no source supplies a value.
func (f *Field[T]) Default(v T) *Field[T] {
	f.DefaultFunc(func() T { return copyDefault(v) })
	f.b.Default = formatValue(v)
	return f
}

// DefaultFunc computes a fallback only when needed.
func (f *Field[T]) DefaultFunc(fn func() T) *Field[T] {
	f.b.HasDefault = true
	f.b.Default = "(dynamic)"
	f.fallback = fn
	return f.Optional()
}

// Separator controls splitting of repeated values. Zero disables splitting.
func (f *Field[T]) Separator(sep rune) *Field[T] { f.b.sep = sep; return f }

// Passthrough preserves the remaining tokens for a child process.
func (f *Field[T]) Passthrough() *Field[T] { f.b.Passthrough = true; f.b.sep = 0; return f.Optional() }

// Counter counts repeated occurrences of an integer flag.
func (f *Field[T]) Counter() *Field[T] { f.b.counter = true; return f }

// Negatable accepts --no-name for a boolean flag.
func (f *Field[T]) Negatable() *Field[T] { f.b.negative = true; return f }

// Path expands home-relative paths and resolves relative names.
func (f *Field[T]) Path() *Field[T] { f.b.path = true; return f }

// ExistingFile validates the expanded path before execution.
func (f *Field[T]) ExistingFile() *Field[T] {
	f.Path()
	return f.Validate(func(v T) error {
		info, err := os.Stat(reflect.ValueOf(v).String())
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file")
		}
		return nil
	})
}

// Parse uses a custom decoder for a scalar input.
func (f *Field[T]) Parse(fn func(string) (T, error)) *Field[T] {
	f.parse = fn
	f.b.custom = true
	return f
}

// Validate checks supplied values and defaults before any field is changed.
func (f *Field[T]) Validate(fn func(T) error) *Field[T] { f.checks = append(f.checks, fn); return f }

// In limits this input to the given typed values.
func (f *Field[T]) In(values ...T) *Field[T] {
	for _, v := range values {
		f.b.Choices = append(f.b.Choices, formatValue(v))
	}
	return f.Validate(func(v T) error {
		for _, allowed := range values {
			if reflect.DeepEqual(v, allowed) {
				return nil
			}
		}
		return fmt.Errorf("expected one of %s", strings.Join(f.b.Choices, ", "))
	})
}

// Complete supplies dynamic suggestions for this input.
func (f *Field[T]) Complete(fn func(context.Context) []string) *Field[T] { f.b.complete = fn; return f }

// prepare defers writes until every input and relationship has passed validation.
func (f *Field[T]) prepare(raw []string, source Source) (func(), error) {
	var value T
	var err error
	switch {
	case source == SourceUnset:
	case source == SourceDefault:
		value = f.fallback()
		if f.b.path {
			err = parseInto(&value, f.b, []string{reflect.ValueOf(value).String()})
		}
	case f.parse != nil:
		value, err = f.parse(raw[len(raw)-1])
	default:
		if f.b.counter && source == SourceCLI {
			raw = []string{strconv.Itoa(len(raw))}
		}
		err = parseInto(&value, f.b, raw)
	}
	if err != nil {
		return nil, err
	}
	if source != SourceUnset {
		for _, check := range f.checks {
			if err := check(value); err != nil {
				return nil, err
			}
		}
	}
	return func() { *f.target = value }, nil
}

// copyDefault gives each invocation its own top-level mutable storage.
// Use DefaultFunc for values with nested mutable state.
func copyDefault[T any](value T) T {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Slice:
		if !v.IsNil() {
			cloned := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(cloned, v)
			return cloned.Interface().(T)
		}
	case reflect.Map:
		if !v.IsNil() {
			cloned := reflect.MakeMapWithSize(v.Type(), v.Len())
			it := v.MapRange()
			for it.Next() {
				cloned.SetMapIndex(it.Key(), it.Value())
			}
			return cloned.Interface().(T)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			cloned := reflect.New(v.Type().Elem())
			cloned.Elem().Set(v.Elem())
			return cloned.Convert(v.Type()).Interface().(T)
		}
	}
	return value
}

// parseInto keeps common flag types and raw child-process arguments off the reflection path.
func parseInto[T any](dst *T, b *binding, values []string) error {
	raw := values[len(values)-1]
	var err error
	switch p := any(dst).(type) {
	case *string:
		if !b.path {
			*p = raw
			return nil
		}
	case *int:
		*p, err = strconv.Atoi(raw)
		return err
	case *int64:
		*p, err = strconv.ParseInt(raw, 10, 64)
		return err
	case *bool:
		*p, err = decodeBool(raw)
		return err
	case **bool:
		var flag bool
		flag, err = decodeBool(raw)
		*p = &flag
		return err
	case *time.Duration:
		*p, err = time.ParseDuration(raw)
		return err
	case *[]string:
		if b.sep == 0 {
			*p = slices.Clone(values)
			return nil
		}
		for _, v := range values {
			for _, part := range splitEscaped(v, b.sep) {
				*p = append(*p, unescapeValue(part, b.sep))
			}
		}
		return nil
	}
	value, err := decodeValues(b.typ, values, b.sep, b.path)
	if err == nil {
		*dst = value.Interface().(T)
	}
	return err
}
