// Package command binds CLI arguments and flags to ordinary Go fields.
// Register pointers to structs with Define and Run methods. Use a factory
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

// Definition declares a command without starting its services.
type Definition interface{ Define(*Command) }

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

// Command receives declarations in Define and invocation details in Run.
type Command struct {
	meta     Help
	owner    Definition
	fields   map[any]string
	inputs   []*binding
	children []Definition
	rules    []relation
	err      error
	call     *invocation
}

// Name sets the spelling used in help and on the command line.
func (c *Command) Name(name string) *Command {
	c.meta.Name = name
	return c
}

// Summary supplies the one-line description shown in command lists.
func (c *Command) Summary(text string) *Command {
	c.meta.Summary = text
	return c
}

// Alias accepts alternate spellings while preserving the canonical path.
func (c *Command) Alias(names ...string) *Command {
	c.meta.Aliases = append(c.meta.Aliases, names...)
	return c
}

// Description supplies expanded command help.
func (c *Command) Description(text string) *Command {
	c.meta.Description = text
	return c
}

// Group places related commands together in help.
func (c *Command) Group(name string) *Command {
	c.meta.Group = name
	return c
}

// Hidden omits this command from listings.
func (c *Command) Hidden() *Command {
	c.meta.Hidden = true
	return c
}

// Deprecated marks the command with migration advice.
func (c *Command) Deprecated(message string) *Command {
	c.meta.Deprecated = message
	return c
}

// Example adds a runnable example to command help.
func (c *Command) Example(description, command string) *Command {
	c.meta.Examples = append(c.meta.Examples, Example{Description: description, Command: command})
	return c
}

// Add registers nested commands. Parent flags are inherited by their children.
func (c *Command) Add(children ...Definition) { c.children = append(c.children, children...) }

// CanonicalName returns the canonical command name, even when called by alias.
func (c *Command) CanonicalName() string { return c.meta.Name }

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
		c.fields[f.Addr().Interface()] = InputName(sf.Name)
	}
}

// InputName returns the default CLI spelling for a Go field name, such as HTTP2Port to http-2-port.
func InputName(name string) string {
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
