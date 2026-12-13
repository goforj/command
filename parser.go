package command

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// UsageError distinguishes invalid input from failures returned by a handler.
type UsageError struct {
	Path string
	Err  error
}

// Error includes the canonical path for nested commands.
func (e *UsageError) Error() string { return e.Path + ": " + e.Err.Error() }

// Unwrap keeps decoder and validator errors available to errors.Is.
func (e *UsageError) Unwrap() error { return e.Err }

// ExitCode recommends the conventional usage status to the executable.
func (e *UsageError) ExitCode() int { return 2 }

type invocation struct {
	ctx           context.Context
	app           *App
	node          *node
	raw           map[*binding][]string
	args          []string
	sources       map[any]Source
	help, version bool
}

// run keeps informational requests independent of input resolution and startup.
func (i *invocation) run(args []string) error {
	if err := i.scan(args); err != nil {
		return &UsageError{i.node.cmd.Path(), err}
	}
	c := *i.node.cmd
	c.call = i
	if i.version {
		_, err := fmt.Fprintln(i.app.out, i.app.version)
		return err
	}
	if i.help || i.node.run == nil {
		return c.PrintHelp()
	}
	if err := i.apply(); err != nil {
		if i.ctx.Err() != nil {
			return i.ctx.Err()
		}
		return &UsageError{c.Path(), err}
	}
	if c.meta.Deprecated != "" {
		fmt.Fprintf(c.Stderr(), "%s is deprecated: %s\n", c.Path(), c.meta.Deprecated)
	}
	for _, b := range i.node.inputs {
		if b.Deprecated != "" && c.Provided(b.target) {
			fmt.Fprintf(c.Stderr(), "%s is deprecated: %s\n", b.Name, b.Deprecated)
		}
	}
	handler := i.node.run
	for _, wrap := range slices.Backward(i.app.middleware) {
		next := handler
		handler = wrap(func(ctx context.Context, cmd *Command) error {
			// Keep Command.Context in sync for Run(*Command) and restore the outer middleware scope.
			parent := cmd.call.ctx
			cmd.call.ctx = ctx
			defer func() { cmd.call.ctx = parent }()
			return next(ctx, cmd)
		})
	}
	return handler(i.ctx, &c)
}

// scan handles command selection and keeps the raw forwarded tail intact.
func (i *invocation) scan(args []string) error {
	if len(args) > 0 && args[0] == "help" && len(i.node.ordered) > 0 {
		i.help = true
		args = args[1:]
	}
	literal := false
	pos := 0
	for len(args) > 0 {
		tok := args[0]
		var arg *binding
		if pos < len(i.node.args) {
			arg = i.node.args[pos]
		}
		if !literal {
			if tok == "--help" || tok == "-h" {
				i.help = true
				return nil
			}
			if tok == "--version" && i.app.version != "" {
				i.version = true
				return nil
			}
			if tok == "--" {
				if arg != nil && arg.Passthrough {
					i.tail(arg, args)
					return nil
				}
				literal = true
				args = args[1:]
				continue
			}
			if len(tok) > 1 && tok[0] == '-' {
				used, err := i.flag(args)
				if used == 0 && arg != nil && arg.Passthrough {
					i.tail(arg, args)
					return nil
				}
				if used == 0 && i.selectDefault() {
					continue
				}
				if err != nil {
					return err
				}
				args = args[used:]
				continue
			}
			if child := i.node.children[tok]; child != nil {
				i.node = child
				args = args[1:]
				continue
			}
		}
		if arg == nil {
			if i.selectDefault() {
				continue
			}
			if len(i.node.ordered) > 0 {
				return unknown("command", tok, i.node)
			}
			return fmt.Errorf("unexpected argument %q", tok)
		}
		if arg.Passthrough {
			i.tail(arg, args)
			return nil
		}
		i.raw[arg] = append(i.raw[arg], tok)
		i.args = append(i.args, tok)
		if !arg.Variadic {
			pos++
		}
		args = args[1:]
	}
	if !i.help {
		i.selectDefault()
	}
	return nil
}

// selectDefault allows explicit children to take precedence over the root fallback.
func (i *invocation) selectDefault() bool {
	if i.node.parent != nil || i.app.defaultName == "" {
		return false
	}
	i.node = i.node.children[i.app.defaultName]
	return true
}

// tail prevents delegated flags from being consumed as parent options.
func (i *invocation) tail(b *binding, rest []string) {
	i.raw[b] = rest
	i.args = append(i.args, rest...)
}

// flag returns zero consumed tokens only for an entirely unrecognized option.
func (i *invocation) flag(args []string) (int, error) {
	tok := args[0]
	key, value, inline := strings.Cut(tok, "=")
	if strings.HasPrefix(tok, "--") {
		b := i.node.lookup[key]
		if b == nil {
			return 0, unknown("flag", key, i.node)
		}
		if b.negative && key == "--no-"+b.Name {
			if inline {
				return 1, fmt.Errorf("%s takes no value", key)
			}
			inline = true
			value = "false"
		}
		return i.accept(b, key, value, inline, args)
	}
	rest := tok[1:]
	for len(rest) > 0 {
		ch, size := utf8.DecodeRuneInString(rest)
		rest = rest[size:]
		key = "-" + string(ch)
		if key == "-h" {
			i.help = true
			return len(args), nil
		}
		b := i.node.lookup[key]
		if b == nil {
			if len(rest)+size == len(tok)-1 {
				return 0, unknown("flag", key, i.node)
			}
			return 1, unknown("flag", key, i.node)
		}
		if (!b.Bool && !b.counter) || strings.HasPrefix(rest, "=") {
			return i.accept(b, key, strings.TrimPrefix(rest, "="), rest != "", args)
		}
		i.raw[b] = append(i.raw[b], "true")
	}
	return 1, nil
}

// accept distinguishes boolean presence from attached false and empty strings.
func (i *invocation) accept(b *binding, key, value string, inline bool, args []string) (int, error) {
	used := 1
	if inline && b.counter {
		return used, fmt.Errorf("%s takes no value", key)
	}
	if !inline {
		if b.Bool || b.counter {
			value = "true"
		} else {
			if len(args) < 2 || len(args[1]) > 1 && args[1][0] == '-' {
				return used, fmt.Errorf("%s requires a value (use %s=value for values beginning with '-')", key, key)
			}
			value = args[1]
			used++
		}
	}
	i.raw[b] = append(i.raw[b], value)
	return used, nil
}

// resolve selects a single source before conversion, so shadowed values cannot fail parsing.
func (i *invocation) resolve(b *binding) ([]string, Source) {
	if values, ok := i.raw[b]; ok {
		return values, SourceCLI
	}
	if b.Env != "" {
		if v, ok := i.app.env(b.Env); ok {
			return []string{v}, SourceEnv
		}
	}
	if i.app.resolve != nil {
		n := i.node
		for n.parent != nil && slices.Contains(n.parent.inputs, b) {
			n = n.parent
		}
		if v, ok := i.app.resolve(n.cmd.Path(), b.Name); ok {
			return []string{v}, SourceConfig
		}
	}
	if b.HasDefault {
		return nil, SourceDefault
	}
	return nil, SourceUnset
}

// apply validates all values before committing any of them to a user receiver.
func (i *invocation) apply() error {
	writes := make([]func(), 0, len(i.node.inputs))
	for _, b := range i.node.inputs {
		values, source := i.resolve(b)
		i.sources[b.target] = source
		name := "--" + b.Name
		if b.arg {
			name = "<" + b.Name + ">"
		}
		if source == SourceUnset && b.Required {
			return fmt.Errorf("missing required %s", name)
		}
		commit, err := b.prepare(values, source)
		if err != nil {
			if b.Sensitive {
				return fmt.Errorf("%s: invalid value", name)
			}
			return fmt.Errorf("%s: %w", name, err)
		}
		writes = append(writes, commit)
	}
	for n := i.node; n != nil; n = n.parent {
		for _, rule := range n.cmd.rules {
			if err := rule.validate(i); err != nil {
				return err
			}
		}
	}
	if err := i.ctx.Err(); err != nil {
		return err
	}
	for _, write := range writes {
		write()
	}
	return nil
}

type relation struct {
	kind    string
	targets []any
}

// Conflicts allows at most one of the inputs to be supplied.
func (c *Command) Conflicts(targets ...any) {
	c.rules = append(c.rules, relation{"conflicts", targets})
}

// Requires requires all dependencies when the first input is supplied.
func (c *Command) Requires(target any, dependencies ...any) {
	c.rules = append(c.rules, relation{"requires", append([]any{target}, dependencies...)})
}

// OneOf requires exactly one of the inputs to be supplied.
func (c *Command) OneOf(targets ...any) { c.rules = append(c.rules, relation{"one of", targets}) }

// check rejects invalid references before invocation.
func (r relation) check(registered map[any]bool) error {
	if len(r.targets) < 2 {
		return errors.New("relationship needs two or more inputs")
	}
	seen := map[any]bool{}
	for _, t := range r.targets {
		if reflect.ValueOf(t).Kind() != reflect.Pointer || !registered[t] || seen[t] {
			return fmt.Errorf("invalid or repeated field in %s", r.kind)
		}
		seen[t] = true
	}
	return nil
}

// validate counts explicit settings, including environment and configuration values.
func (r relation) validate(i *invocation) error {
	count := 0
	var names []string
	for _, t := range r.targets {
		if i.sources[t] > SourceDefault {
			count++
		}
		for _, b := range i.node.inputs {
			if b.target == t {
				names = append(names, b.Name)
				break
			}
		}
	}
	if r.kind == "conflicts" && count > 1 || r.kind == "requires" && i.sources[r.targets[0]] > SourceDefault && count < len(names) || r.kind == "one of" && count != 1 {
		return fmt.Errorf("%s: %s", r.kind, strings.Join(names, ", "))
	}
	return nil
}

// unknown suggests only visible spellings and bounds edit-distance work.
func unknown(kind, word string, n *node) error {
	best := ""
	distance := 3
	consider := func(key string) {
		if len(word) > 96 || len(key) > 96 {
			return
		}
		d := editDistance(word, key)
		if d < distance || d == distance && key < best {
			best, distance = key, d
		}
	}
	if kind == "flag" {
		for k, b := range n.lookup {
			if !b.Hidden {
				consider(k)
			}
		}
	} else {
		for k, ch := range n.children {
			if !ch.cmd.meta.Hidden {
				consider(k)
			}
		}
	}
	if best != "" {
		return fmt.Errorf("unknown %s %q, did you mean %q?", kind, word, best)
	}
	return fmt.Errorf("unknown %s %q", kind, word)
}

// editDistance uses a single row for short option names.
func editDistance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 0; i < len(a); i++ {
		prev := i
		row[0] = i + 1
		for j := 0; j < len(b); j++ {
			cost := 0
			if a[i] != b[j] {
				cost = 1
			}
			row[j+1], prev = min(row[j]+1, row[j+1]+1, prev+cost), row[j+1]
		}
	}
	return row[len(b)]
}
