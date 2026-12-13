package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
)

// App holds the registered commands. Finish configuration before the first use.
type App struct {
	name, version, defaultName string
	root                       Definition
	entries                    []Definition
	factories                  []func() Definition
	renderer                   HelpRenderer
	diagnostics                ErrorRenderer
	in                         io.Reader
	out, errOut                io.Writer
	env                        func(string) (string, bool)
	resolve                    func(string, string) (string, bool)
	middleware                 []Middleware
	once                       sync.Once
	tree                       *node
	err                        error
	busy                       atomic.Bool
}

// New sets process streams and environment lookup without reading arguments.
func New(name string) *App {
	return &App{
		name:     name,
		in:       os.Stdin,
		out:      os.Stdout,
		errOut:   os.Stderr,
		env:      os.LookupEnv,
		renderer: HelpOptions{ShowDefaults: true, ShowAliases: true, ShowExamples: true, ShowEnv: true},
	}
}

// Add registers existing receivers for sequential execution.
func (a *App) Add(commands ...Definition) { a.entries = append(a.entries, commands...) }

// Factory registers a constructor for independent concurrent invocations.
// Constructors must be side-effect free because help also builds the command tree.
func (a *App) Factory[T Definition](newCommand func() T) {
	a.factories = append(a.factories, func() Definition {
		if newCommand == nil {
			return nil
		}
		return newCommand()
	})
}

// Root supplies global flags or a handler for a single-command executable.
func (a *App) Root(root Definition) { a.root = root }

// Default selects a child when the root receives no command.
func (a *App) Default(name string) { a.defaultName = name }

// Version enables --version on the executable.
func (a *App) Version(version string) { a.version = version }

// Streams replaces the process streams for embedded applications and tests.
func (a *App) Streams(in io.Reader, out, errOut io.Writer) { a.in = in; a.out = out; a.errOut = errOut }

// LookupEnv supplies a per-app environment lookup without changing process state.
func (a *App) LookupEnv(lookup func(string) (string, bool)) { a.env = lookup }

// Resolve reads configuration by canonical declaring path and input name.
func (a *App) Resolve(lookup func(path, name string) (string, bool)) { a.resolve = lookup }

// Help configures the built-in renderer.
func (a *App) Help(options HelpOptions) { a.renderer = options }

// HelpRenderer replaces the entire presentation layer.
func (a *App) HelpRenderer(renderer HelpRenderer) { a.renderer = renderer }

// HelpFunc installs a function as the help renderer.
func (a *App) HelpFunc(fn HelpFunc) { a.renderer = fn }

// Handler executes a parsed invocation.
type Handler func(context.Context, *Command) error

// Middleware surrounds execution after validation. Pass a derived context to next to scope it to downstream handlers.
type Middleware func(Handler) Handler

// Use wraps commands in registration order, with the first middleware outermost.
func (a *App) Use(m ...Middleware) { a.middleware = append(a.middleware, m...) }

// Validate checks declarations without parsing arguments or starting handlers.
func (a *App) Validate() error { _, err := a.model(); return err }

// Describe returns detached metadata without exposing bound fields or secret values.
func (a *App) Describe() (Help, error) {
	n, err := a.model()
	if err != nil {
		return Help{}, err
	}
	return n.help(), nil
}

// model shares immutable declarations only when receivers are stable.
func (a *App) model() (*node, error) {
	if len(a.factories) != 0 {
		return a.build()
	}
	a.once.Do(func() { a.tree, a.err = a.build() })
	return a.tree, a.err
}

// build keeps factories out of package initialization and the global namespace.
func (a *App) build() (*node, error) {
	c := &Command{meta: Help{Name: a.name}}
	if a.root != nil {
		c = declare(a.root)
		if c.meta.Name != a.name {
			return nil, fmt.Errorf("root must define %q", a.name)
		}
	}
	c.children = append(c.children, a.entries...)
	for _, create := range a.factories {
		c.children = append(c.children, create())
	}
	n, err := compile(c, nil, map[Definition]bool{})
	if err != nil {
		return nil, err
	}
	if a.defaultName != "" && n.children[a.defaultName] == nil {
		return nil, fmt.Errorf("unknown default command %q", a.defaultName)
	}
	if a.version != "" {
		if n.hasFlag("--version") {
			return nil, errors.New("--version is reserved")
		}
		n.cmd.meta.Flags = append(n.cmd.meta.Flags, Input{Name: "version", Bool: true, Help: "Show version"})
	}
	return n, nil
}

// hasFlag checks descendants for collisions with app-wide switches.
func (n *node) hasFlag(key string) bool {
	if n.lookup[key] != nil {
		return true
	}
	for _, child := range n.ordered {
		if child.hasFlag(key) {
			return true
		}
	}
	return false
}

// declare captures field identity only during registration.
func declare(owner Definition) *Command {
	c := &Command{owner: owner, fields: map[any]string{}}
	v := reflect.ValueOf(owner)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		c.fail("expected a non-nil command struct pointer, got %T", owner)
		return c
	}
	c.indexFields(v.Elem())
	owner.Define(c)
	c.fields = nil
	return c
}

// ErrBusy prevents concurrent writes to shared command receivers.
var ErrBusy = errors.New("command already running on shared receivers, use Factory for concurrent calls")

// acquire guards callbacks as well as field writes because both may access a registered receiver.
func (a *App) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if (a.root != nil || len(a.entries) > 0) && !a.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	return nil
}

// release leaves factory-only apps independent of the shared receiver lock.
func (a *App) release() {
	if a.root != nil || len(a.entries) > 0 {
		a.busy.Store(false)
	}
}

// Run parses args without the executable name. It returns errors to the caller.
func (a *App) Run(ctx context.Context, args []string) error {
	if err := a.acquire(ctx); err != nil {
		return err
	}
	defer a.release()
	n, err := a.model()
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "__complete" {
		for _, word := range suggestions(ctx, n, args[1:]) {
			if _, err := fmt.Fprintln(a.out, word); err != nil {
				return err
			}
		}
		return nil
	}
	call := &invocation{ctx: ctx, app: a, node: n, sources: map[any]Source{}, raw: map[*binding][]string{}}
	return call.run(args)
}

// Complete returns candidates for the last argument, including an empty prefix.
// Like Run, it returns ErrBusy when shared receivers are in use.
func (a *App) Complete(ctx context.Context, words []string) ([]string, error) {
	if err := a.acquire(ctx); err != nil {
		return nil, err
	}
	defer a.release()
	n, err := a.model()
	if err != nil {
		return nil, err
	}
	return suggestions(ctx, n, words), nil
}

// suggestions resolves a callback only for the requested input.
func suggestions(ctx context.Context, n *node, words []string) []string {
	return complete(n.help(), words, func(path, name string, positional bool) []string {
		selected := n
		for _, part := range strings.Fields(path)[1:] {
			selected = selected.children[part]
		}
		for _, b := range selected.inputs {
			if b.arg == positional && b.Name == name && b.complete != nil {
				return b.complete(ctx)
			}
		}
		return nil
	})
}
