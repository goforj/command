// Package command binds CLI arguments and flags to ordinary Go fields.
// Register pointers to structs with Signature and Run methods. Use a factory
// when concurrent invocations need independent receivers.
package command

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode"
)

// Signature declares a command without starting its services.
type Signature interface{ Signature(*Command) }

// Source identifies the winning input when a zero value alone is ambiguous.
type Source uint8

const (
	// SourceUnset identifies an omitted input without a default.
	SourceUnset Source = iota
	// SourceDefault identifies a declared fallback.
	SourceDefault
	// SourceConfig identifies an external configuration value.
	SourceConfig
	// SourceEnv identifies a value supplied by the environment.
	SourceEnv
	// SourceCLI identifies an explicit command-line argument or flag.
	SourceCLI
)

// Command receives declarations in Signature and invocation details in Run.
type Command struct {
	meta     Help
	owner    Signature
	fields   map[any]string
	inputs   []*binding
	children []Signature
	rules    []relation
	err      error
	call     *invocation
}

// Define sets the public command name and its one-line summary.
func (c *Command) Define(name, summary string) { c.meta.Name = name; c.meta.Summary = summary }

// Alias accepts alternate spellings while preserving the canonical path.
func (c *Command) Alias(names ...string) { c.meta.Aliases = append(c.meta.Aliases, names...) }

// Description supplies expanded command help.
func (c *Command) Description(text string) { c.meta.Description = text }

// Group places related commands together in help.
func (c *Command) Group(name string) { c.meta.Group = name }

// Hidden omits this command from listings.
func (c *Command) Hidden() { c.meta.Hidden = true }

// Deprecated marks the command with migration advice.
func (c *Command) Deprecated(message string) { c.meta.Deprecated = message }

// Example adds a runnable example to command help.
func (c *Command) Example(description, command string) {
	c.meta.Examples = append(c.meta.Examples, Example{Description: description, Command: command})
}

// Add registers nested commands. Parent flags are inherited by their children.
func (c *Command) Add(children ...Signature) { c.children = append(c.children, children...) }

// Name returns the canonical command name, even when called by alias.
func (c *Command) Name() string { return c.meta.Name }

// Path includes the executable and canonical parent names.
func (c *Command) Path() string { return c.meta.Path }

// Context returns the caller's context during Run.
func (c *Command) Context() context.Context { return c.call.ctx }

// Args returns the positional tokens, including any forwarded tail.
func (c *Command) Args() []string { return append([]string(nil), c.call.args...) }

// Source reports how a registered field acquired its current value.
func (c *Command) Source(field any) Source {
	if reflect.ValueOf(field).Kind() != reflect.Pointer {
		return SourceUnset
	}
	return c.call.sources[field]
}

// Provided distinguishes explicit input from a default or environment value.
func (c *Command) Provided(field any) bool { return c.Source(field) == SourceCLI }

// Stdin supplies the invocation's input stream.
func (c *Command) Stdin() io.Reader { return c.call.app.in }

// Stdout supplies the invocation's output stream.
func (c *Command) Stdout() io.Writer { return c.call.app.out }

// Stderr supplies the invocation's diagnostic stream.
func (c *Command) Stderr() io.Writer { return c.call.app.errOut }

// PrintHelp renders the selected command with its inherited flags.
func (c *Command) PrintHelp() error {
	n := c.call.node
	h := n.help()
	for p := n.parent; p != nil; p = p.parent {
		h.Flags = append(cloneInputs(p.cmd.meta.Flags), h.Flags...)
	}
	return c.call.app.renderer.Render(c.Stdout(), h)
}

// fail retains the first declaration error so fluent calls can finish.
func (c *Command) fail(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, args...)
	}
}

// indexFields confines name inference to addressable fields on the registered receiver.
func (c *Command) indexFields(v reflect.Value) {
	for i := 0; i < v.NumField(); i++ {
		sf := v.Type().Field(i)
		f := v.Field(i)
		if !sf.IsExported() || sf.Type.Size() == 0 {
			continue
		}
		if sf.Anonymous && f.Kind() == reflect.Struct {
			c.indexFields(f)
			continue
		}
		c.fields[f.Addr().Interface()] = kebab(sf.Name)
	}
}

// kebab splits acronym boundaries and digit runs consistently for help and parsing.
func kebab(name string) string {
	var b strings.Builder
	r := []rune(name)
	for i, ch := range r {
		if ch == '_' {
			b.WriteRune('-')
			continue
		}
		if i > 0 && r[i-1] != '_' {
			prev := r[i-1]
			boundary := unicode.IsDigit(prev) != unicode.IsDigit(ch)
			if unicode.IsUpper(ch) && (unicode.IsLower(prev) || i+1 < len(r) && unicode.IsLower(r[i+1])) {
				boundary = true
			}
			if boundary {
				b.WriteRune('-')
			}
		}
		b.WriteRune(unicode.ToLower(ch))
	}
	return b.String()
}
