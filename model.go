package command

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode"
)

type node struct {
	cmd          *Command
	parent       *node
	children     map[string]*node
	ordered      []*node
	inputs, args []*binding
	lookup       map[string]*binding
	run          Handler
}

// validName restricts declarations to single, unambiguous tokens.
func validName(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_:.", r) {
			return false
		}
	}
	return true
}

// compile performs grammar checks before parsing any user data.
func compile(c *Command, parent *node, seen map[Definition]bool) (*node, error) {
	if c.err != nil {
		return nil, c.err
	}
	name := c.CanonicalName()
	if !validName(name) || name == "__complete" || name == "help" {
		return nil, fmt.Errorf("invalid or reserved command name %q", name)
	}
	n := &node{cmd: c, parent: parent, children: map[string]*node{}, lookup: map[string]*binding{}}
	c.meta.Path = name
	if parent != nil {
		c.meta.Path = parent.cmd.Path() + " " + name
		for k, v := range parent.lookup {
			n.lookup[k] = v
		}
		n.inputs = append(n.inputs, parent.inputs...)
	} else {
		c.meta.Flags = append(c.meta.Flags, Input{Name: "help", Short: 'h', Bool: true, Help: "Show help"})
	}
	// A Definition can create a fresh child of its own type on every call.
	if len(seen) >= 128 {
		return nil, fmt.Errorf("command tree exceeds 128 levels at %s", name)
	}
	if seen[c.owner] {
		return nil, fmt.Errorf("recursive command %s", c.Path())
	}
	seen[c.owner] = true
	defer delete(seen, c.owner)
	switch h := c.owner.(type) {
	case interface{ Run(*Command) error }:
		n.run = func(_ context.Context, cmd *Command) error { return h.Run(cmd) }
	case interface{ Run(context.Context) error }:
		n.run = func(ctx context.Context, _ *Command) error { return h.Run(ctx) }
	case interface{ Run() error }:
		n.run = func(context.Context, *Command) error { return h.Run() }
	default:
		if len(c.children) == 0 {
			return nil, fmt.Errorf("%s needs a Run method or subcommands", c.Path())
		}
	}
	if err := n.register(); err != nil {
		return nil, fmt.Errorf("%s: %w", c.Path(), err)
	}
	for _, owner := range c.children {
		child, err := compile(declare(owner), n, seen)
		if err != nil {
			return nil, err
		}
		for _, key := range append([]string{child.cmd.CanonicalName()}, child.cmd.meta.Aliases...) {
			if !validName(key) || key == "help" || key == "__complete" || n.children[key] != nil {
				return nil, fmt.Errorf("%s: invalid or duplicate command %q", c.Path(), key)
			}
			n.children[key] = child
		}
		n.ordered = append(n.ordered, child)
	}
	return n, nil
}

// register checks positions and all public spellings including inherited flags.
func (n *node) register() error {
	targets := map[any]bool{}
	for _, b := range n.inputs {
		targets[b.target] = true
	}
	for _, b := range n.cmd.inputs {
		if targets[b.target] || !validName(b.Name) {
			return fmt.Errorf("invalid or repeated input %q", b.Name)
		}
		targets[b.target] = true
		if err := b.check(); err != nil {
			return fmt.Errorf("%s: %w", b.Name, err)
		}
		if b.arg {
			if len(n.cmd.children) > 0 {
				return fmt.Errorf("cannot mix positional arguments and subcommands")
			}
			for _, prev := range n.args {
				if prev.Name == b.Name || prev.Variadic || !prev.Required && b.Required {
					return fmt.Errorf("invalid positional argument after %s", prev.Name)
				}
			}
			n.args = append(n.args, b)
			n.cmd.meta.Args = append(n.cmd.meta.Args, b.describe())
		} else {
			if b.negative {
				b.Aliases = append(b.Aliases, "no-"+b.Name)
			}
			keys := []string{"--" + b.Name}
			for _, alias := range b.Aliases {
				if !validName(alias) {
					return fmt.Errorf("invalid alias %q", alias)
				}
				keys = append(keys, aliasSpelling(alias))
			}
			if b.Short != 0 {
				if !unicode.IsLetter(b.Short) && !unicode.IsDigit(b.Short) {
					return fmt.Errorf("invalid short name %q", b.Short)
				}
				keys = append(keys, "-"+string(b.Short))
			}
			for _, key := range keys {
				if key == "--help" || key == "-h" || n.lookup[key] != nil {
					return fmt.Errorf("duplicate flag %s", key)
				}
				n.lookup[key] = b
			}
			n.cmd.meta.Flags = append(n.cmd.meta.Flags, b.describe())
		}
		n.inputs = append(n.inputs, b)
	}
	for _, rule := range n.cmd.rules {
		if err := rule.check(targets); err != nil {
			return err
		}
	}
	return nil
}

// check keeps type-dependent modifiers from silently changing meaning.
func (b *binding) check() error {
	if b.Passthrough && (b.custom || b.sep != 0) {
		return fmt.Errorf("passthrough cannot split or convert forwarded arguments")
	}
	if !b.valid() {
		return fmt.Errorf("nil input callback")
	}
	if !b.custom {
		if err := checkType(b.typ); err != nil {
			return err
		}
	}
	if b.arg && (b.counter || b.negative || b.Short != 0 || len(b.Aliases) > 0) {
		return fmt.Errorf("flag modifier on argument")
	}
	if b.Passthrough && (!b.arg || b.typ != reflect.TypeFor[[]string]()) {
		return fmt.Errorf("passthrough requires a []string argument")
	}
	if b.negative && !b.Bool {
		return fmt.Errorf("negation requires a boolean")
	}
	if b.counter && (b.typ.Kind() < reflect.Int || b.typ.Kind() > reflect.Uint64) {
		return fmt.Errorf("counter requires an integer")
	}
	if b.path && (b.typ.Kind() != reflect.String || b.custom) {
		return fmt.Errorf("path requires a string")
	}
	return nil
}

// describe redacts sensitive defaults before custom renderers receive any metadata.
func (b *binding) describe() Input {
	i := b.Input
	if b.counter {
		i.Bool = true
	}
	if i.Sensitive {
		i.Default = ""
		i.HasDefault = false
		i.Choices = nil
	}
	return i
}

// help returns independent metadata for callers that customize presentation.
func (n *node) help() Help {
	h := n.cmd.meta
	h.Aliases = slices.Clone(h.Aliases)
	h.Examples = slices.Clone(h.Examples)
	h.Flags = cloneInputs(h.Flags)
	h.Args = cloneInputs(h.Args)
	for _, child := range n.ordered {
		h.Commands = append(h.Commands, child.help())
	}
	return h
}

// cloneInputs detaches nested slices from the registered grammar.
func cloneInputs(inputs []Input) []Input {
	out := slices.Clone(inputs)
	for i := range out {
		out[i].Aliases = slices.Clone(out[i].Aliases)
		out[i].Choices = slices.Clone(out[i].Choices)
	}
	return out
}

// aliasSpelling keeps single-rune aliases consistent across parsing and presentation.
func aliasSpelling(alias string) string {
	if len([]rune(alias)) == 1 {
		return "-" + alias
	}
	return "--" + alias
}
