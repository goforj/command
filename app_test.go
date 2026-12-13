package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// appTestCommand keeps test declarations independent from invocation callbacks.
type appTestCommand struct {
	io.LimitedReader
	A, B        string
	Enabled     bool
	Count       int
	Tail        []string
	Unsupported chan int
	Empty       struct{}
	declaration func(*Command)
	execute     func(*Command) error
}

// Signature delegates declarations to each test's explicit grammar.
func (v *appTestCommand) Signature(c *Command) {
	c.Define("tool", "Test command")
	if v.declaration != nil {
		v.declaration(c)
	}
}

// Run delegates execution without changing shared test state implicitly.
func (v *appTestCommand) Run(c *Command) error {
	if v.execute != nil {
		return v.execute(c)
	}
	return nil
}

// appTestGroup exercises containers without an execution method.
type appTestGroup struct {
	name     string
	children []Signature
}

// Signature declares a container and its children.
func (v *appTestGroup) Signature(c *Command) { c.Define(v.name, "group"); c.Add(v.children...) }

// appTestContextCommand exercises the context-only execution contract.
type appTestContextCommand struct{ got context.Context }

// Signature declares the context-only command.
func (v *appTestContextCommand) Signature(c *Command) { c.Define("context", "") }

// Run records the context supplied through the adapter.
func (v *appTestContextCommand) Run(ctx context.Context) error { v.got = ctx; return nil }

// appTestPlainCommand exercises commands without invocation parameters.
type appTestPlainCommand struct{ ran bool }

// Signature declares the plain command.
func (v *appTestPlainCommand) Signature(c *Command) { c.Define("plain", "") }

// Run records plain command execution.
func (v *appTestPlainCommand) Run() error { v.ran = true; return nil }

// appTestValueCommand supplies an invalid receiver shape.
type appTestValueCommand int

// Signature satisfies the interface while intentionally using a value receiver.
func (v appTestValueCommand) Signature(c *Command) { c.Define("value", "") }

// appTestFailWriter returns an observable output failure.
type appTestFailWriter struct{ err error }

// Write exposes output error propagation.
func (v appTestFailWriter) Write([]byte) (int, error) { return 0, v.err }

// appTestApp isolates streams and environment for deterministic invocations.
func appTestApp(root Signature) (*App, *bytes.Buffer, *bytes.Buffer) {
	a := New("tool")
	var out, diagnostic bytes.Buffer
	a.Streams(strings.NewReader("input"), &out, &diagnostic)
	a.LookupEnv(func(string) (string, bool) { return "", false })
	if root != nil {
		a.Root(root)
	}
	return a, &out, &diagnostic
}

// TestAppMetadataAndExecution checks detached help, middleware order, and invocation accessors.
func TestAppMetadataAndExecution(t *testing.T) {
	root := &appTestCommand{}
	var events []string
	root.declaration = func(c *Command) {
		c.Alias("alias")
		c.Description("description")
		c.Group("group")
		c.Hidden()
		c.Deprecated("use new")
		c.Example("example", "tool --a value")
		c.Flag(&root.A).Alias("alternate").In("one", "two").Default("one")
		c.Flag(&root.Enabled).Negatable()
		c.Flag(&root.Count).Counter()
		c.Arg(&root.Tail).Optional()
	}
	ctx := context.WithValue(context.Background(), struct{}{}, "context")
	root.execute = func(c *Command) error {
		events = append(events, "run")
		if c.Name() != "tool" || c.Path() != "tool" || c.Context() != ctx {
			t.Fatal("invocation identity")
		}
		if !c.Provided(&root.A) || c.Source(&root.A) != SourceCLI {
			t.Fatal("input source")
		}
		body, err := io.ReadAll(c.Stdin())
		if err != nil || string(body) != "input" {
			t.Fatal("stdin")
		}
		if _, err = io.WriteString(c.Stdout(), "output"); err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(c.Stderr(), "diagnostic"); err != nil {
			t.Fatal(err)
		}
		args := c.Args()
		args[0] = "mutated"
		if c.Args()[0] != "tail" {
			t.Fatal("args not detached")
		}
		return c.PrintHelp()
	}
	a, out, diagnostic := appTestApp(root)
	a.Use(func(next Handler) Handler {
		return func(ctx context.Context, c *Command) error {
			events = append(events, "first before")
			err := next(ctx, c)
			events = append(events, "first after")
			return err
		}
	}, func(next Handler) Handler {
		return func(ctx context.Context, c *Command) error {
			events = append(events, "second before")
			err := next(ctx, c)
			events = append(events, "second after")
			return err
		}
	})
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := a.Describe()
	if err != nil {
		t.Fatal(err)
	}
	if h.Description != "description" || h.Group != "group" || !h.Hidden || h.Deprecated != "use new" {
		t.Fatalf("%+v", h)
	}
	h.Aliases[0] = "changed"
	h.Examples[0].Command = "changed"
	h.Flags[1].Aliases[0] = "changed"
	h.Flags[1].Choices[0] = "changed"
	again, _ := a.Describe()
	if again.Aliases[0] != "alias" || again.Examples[0].Command == "changed" || again.Flags[1].Aliases[0] != "alternate" || again.Flags[1].Choices[0] != "one" {
		t.Fatal("metadata not detached")
	}
	if err = a.Run(ctx, []string{"--a", "two", "tail"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(events, []string{"first before", "second before", "run", "second after", "first after"}) {
		t.Fatal(events)
	}
	if !strings.Contains(out.String(), "output") || !strings.Contains(diagnostic.String(), "deprecated") {
		t.Fatal(out, diagnostic)
	}
}

// TestAppContainersAndFactories checks all handler adapters and fresh factory receivers.
func TestAppContainersAndFactories(t *testing.T) {
	contextCommand := &appTestContextCommand{}
	plain := &appTestPlainCommand{}
	a, _, _ := appTestApp(nil)
	a.Add(contextCommand, plain)
	a.Default("plain")
	if err := a.Run(context.Background(), nil); err != nil || !plain.ran {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.Run(ctx, []string{"context"}); err != nil || contextCommand.got != ctx {
		t.Fatal(err)
	}
	b, _, _ := appTestApp(nil)
	var mu sync.Mutex
	count := 0
	b.Factory(func() *appTestPlainCommand { mu.Lock(); count++; mu.Unlock(); return &appTestPlainCommand{} })
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.Run(context.Background(), []string{"plain"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count != 4 {
		t.Fatal(count)
	}
}

// TestAppSharedConcurrency prevents simultaneous writes to registered receivers.
func TestAppSharedConcurrency(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	root := &appTestCommand{execute: func(*Command) error { close(entered); <-release; return nil }}
	a, _, _ := appTestApp(root)
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), nil) }()
	<-entered
	if err := a.Run(context.Background(), nil); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestAppInformationAndCompletion checks custom rendering, versioning, and callback routing.
func TestAppInformationAndCompletion(t *testing.T) {
	child := &appTestCommand{}
	child.declaration = func(c *Command) {
		c.Define("child", "")
		c.Flag(&child.A).Complete(func(ctx context.Context) []string { return []string{"apple", "apricot"} })
		c.Flag(&child.B).In("static")
	}
	a, out, _ := appTestApp(nil)
	a.Add(child)
	a.Version("v1")
	h, err := a.Describe()
	if err != nil || h.Flags[1].Name != "version" {
		t.Fatal(h, err)
	}
	words, err := a.Complete(context.Background(), []string{"child", "--a", "ap"})
	if err != nil || !reflect.DeepEqual(words, []string{"apple", "apricot"}) {
		t.Fatal(words, err)
	}
	words, err = a.Complete(context.Background(), []string{"child", "--b", ""})
	if err != nil || !reflect.DeepEqual(words, []string{"static"}) {
		t.Fatal(words, err)
	}
	if err = a.Run(context.Background(), []string{"__complete", "child", "--a", "ap"}); err != nil || out.String() != "apple\napricot\n" {
		t.Fatal(out, err)
	}
	outputErr := errors.New("output failed")
	a.Streams(nil, appTestFailWriter{outputErr}, io.Discard)
	if err = a.Run(context.Background(), []string{"__complete", "child", "--a", ""}); !errors.Is(err, outputErr) {
		t.Fatal(err)
	}
	a.Streams(nil, out, io.Discard)
	out.Reset()
	if err = a.Run(context.Background(), []string{"--version"}); err != nil || out.String() != "v1\n" {
		t.Fatal(out, err)
	}
	a.Help(HelpOptions{Compact: true})
	if err = a.Run(context.Background(), []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("renderer failed")
	a.HelpRenderer(HelpFunc(func(io.Writer, Help) error { return sentinel }))
	if err = a.Run(context.Background(), []string{"--help"}); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	a.HelpFunc(func(io.Writer, Help) error { return nil })
	if err = a.Run(context.Background(), []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err = a.Run(canceled, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// TestAppRegistrationFailures rejects ambiguous or unsupported declarations before execution.
func TestAppRegistrationFailures(t *testing.T) {
	cases := []struct {
		name      string
		configure func(*App, *appTestCommand)
	}{
		{"root name", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Define("other", "") } }},
		{"default", func(a *App, r *appTestCommand) { a.Default("missing") }},
		{"version", func(a *App, r *appTestCommand) {
			a.Version("v1")
			r.declaration = func(c *Command) { c.Flag(&r.A).Name("version") }
		}},
		{"invalid owner", func(a *App, r *appTestCommand) { a.Root(nil); a.Add(appTestValueCommand(1)) }},
		{"bad command", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Define("bad name", "") }
			a.Root(nil)
			a.Add(r)
		}},
		{"reserved command", func(a *App, r *appTestCommand) { a.Root(nil); a.Add(&appTestGroup{name: "help"}) }},
		{"recursive", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Add(r) } }},
		{"missing run", func(a *App, r *appTestCommand) { a.Root(nil); a.Add(&appTestGroup{name: "empty"}) }},
		{"duplicate child", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Add(&appTestPlainCommand{}, &appTestPlainCommand{}) }
		}},
		{"bad child alias", func(a *App, r *appTestCommand) {
			child := &appTestCommand{declaration: func(c *Command) { c.Define("child", ""); c.Alias("bad alias") }}
			r.declaration = func(c *Command) { c.Add(child) }
		}},
		{"repeat input", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A); c.Flag(&r.A) } }},
		{"bad input", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Name("") } }},
		{"unsupported", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.Unsupported) } }},
		{"arg modifier", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Arg(&r.A).Short('a') } }},
		{"bad passthrough", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Passthrough() } }},
		{"bad negation", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Negatable() } }},
		{"bad counter", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Counter() } }},
		{"bad path", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.Count).Path() } }},
		{"arg and children", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Arg(&r.A); c.Add(&appTestPlainCommand{}) }
		}},
		{"arg duplicate name", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Arg(&r.A); c.Arg(&r.B).Name("a") }
		}},
		{"arg after variadic", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Arg(&r.Tail); c.Arg(&r.A) } }},
		{"required after optional", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Arg(&r.A).Optional(); c.Arg(&r.B) }
		}},
		{"bad alias", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Alias("bad alias") } }},
		{"bad short", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Short('!') } }},
		{"reserved flag", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A).Name("help") } }},
		{"duplicate flag", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { c.Flag(&r.A); c.Flag(&r.B).Name("a") }
		}},
		{"invalid relation", func(a *App, r *appTestCommand) { r.declaration = func(c *Command) { c.Flag(&r.A); c.OneOf(&r.A) } }},
		{"foreign field", func(a *App, r *appTestCommand) {
			r.declaration = func(c *Command) { other := ""; c.Flag(&other); c.fail("second error") }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &appTestCommand{}
			a, _, _ := appTestApp(r)
			tc.configure(a, r)
			if err := a.Validate(); err == nil {
				t.Fatal("accepted invalid declaration")
			}
			if _, err := a.Describe(); err == nil {
				t.Fatal("Describe accepted invalid declaration")
			}
			if _, err := a.Complete(context.Background(), nil); err == nil {
				t.Fatal("Complete accepted invalid declaration")
			}
			if err := a.Run(context.Background(), nil); err == nil {
				t.Fatal("Run accepted invalid declaration")
			}
		})
	}
}

// TestAppNamesAndSensitiveMetadata checks inferred names and redaction before rendering.
func TestAppNamesAndSensitiveMetadata(t *testing.T) {
	for in, want := range map[string]string{"HTTPServer": "http-server", "HTTP2Port": "http-2-port", "Some_Name": "some-name", "A": "a"} {
		if got := kebab(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	for _, name := range []string{"", "-bad", "bad name"} {
		if validName(name) {
			t.Fatal(name)
		}
	}
	r := &appTestCommand{}
	r.declaration = func(c *Command) {
		c.Flag(&r.N)
		c.Flag(&r.A).Sensitive().Default("secret").In("secret")
		c.Flag(&r.Count).Counter().Alias("v")
	}
	a, _, _ := appTestApp(r)
	h, err := a.Describe()
	if err != nil {
		t.Fatal(err)
	}
	if h.Flags[1].Name != "n" || h.Flags[2].HasDefault || h.Flags[2].Default != "" || len(h.Flags[2].Choices) > 0 || !h.Flags[3].Bool {
		t.Fatal(h.Flags)
	}
}

// TestAppInheritedFlags checks parent help, declaring paths, and nested version collisions.
func TestAppInheritedFlags(t *testing.T) {
	root, child := &appTestCommand{}, &appTestCommand{}
	root.declaration = func(c *Command) { c.Flag(&root.A); c.Add(child) }
	child.declaration = func(c *Command) { c.Define("child", ""); c.Flag(&child.B).Short('b') }
	child.execute = func(c *Command) error {
		if c.Source("unregistered") != SourceUnset {
			t.Fatal("invalid source argument")
		}
		if root.A != "config" || child.B != "value" {
			t.Fatal(root.A, child.B)
		}
		return c.PrintHelp()
	}
	a, _, _ := appTestApp(root)
	a.Resolve(func(path, name string) (string, bool) {
		if name == "a" {
			if path != "tool" {
				t.Fatal(path)
			}
			return "config", true
		}
		return "", false
	})
	var rendered Help
	a.HelpFunc(func(_ io.Writer, h Help) error { rendered = h; return nil })
	if err := a.Run(context.Background(), []string{"child", "-b", "value"}); err != nil {
		t.Fatal(err)
	}
	if rendered.Path != "tool child" || len(rendered.Flags) != 3 {
		t.Fatal(rendered)
	}
	versionRoot, versionChild := &appTestCommand{}, &appTestCommand{}
	versionRoot.declaration = func(c *Command) { c.Add(versionChild) }
	versionChild.declaration = func(c *Command) { c.Define("child", ""); c.Flag(&versionChild.A).Name("version") }
	versionApp, _, _ := appTestApp(versionRoot)
	versionApp.Version("v1")
	if err := versionApp.Validate(); err == nil {
		t.Fatal("allowed child --version collision")
	}
	invalid := &appTestCommand{}
	invalid.declaration = func(c *Command) { c.Flag(&invalid.A).Parse(nil) }
	invalidApp, _, _ := appTestApp(invalid)
	if err := invalidApp.Validate(); err == nil {
		t.Fatal("allowed nil parser")
	}
}

// TestDirectContext scopes middleware values and cancellation to the downstream call.
func TestDirectContext(t *testing.T) {
	parent := t.Context()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	standard := &appTestContextCommand{}
	rich := &appTestCommand{}
	var initial *Command
	rich.execute = func(c *Command) error {
		if c != initial || c.Context() != ctx {
			t.Fatal("command handler lost the invocation or derived context")
		}
		return nil
	}
	a := New("app")
	a.Add(standard, rich)
	a.Use(func(next Handler) Handler {
		return func(current context.Context, c *Command) error {
			if current != parent || c.Context() != parent {
				t.Fatal("incorrect initial context")
			}
			initial = c
			err := next(ctx, c)
			if c.Context() != parent {
				t.Fatal("downstream context leaked into caller")
			}
			return err
		}
	}, func(next Handler) Handler {
		return func(current context.Context, c *Command) error {
			if current != ctx || c.Context() != current || c != initial {
				t.Fatal("downstream middleware received inconsistent metadata")
			}
			return next(current, c)
		}
	})
	for _, name := range []string{"context", "tool"} {
		if err := a.Run(parent, []string{name}); err != nil {
			t.Fatal(err)
		}
	}
	if standard.got != ctx {
		t.Fatal("context handler did not receive derived context")
	}
	cancel()
	if !errors.Is(standard.got.Err(), context.Canceled) || parent.Err() != nil {
		t.Fatal("cancellation escaped its scope")
	}
}

// TestCompletionInputIdentity keeps positional and named suggestions separate even across command scopes.
func TestCompletionInputIdentity(t *testing.T) {
	root, child := &appTestCommand{}, &appTestCommand{}
	root.declaration = func(c *Command) {
		c.Flag(&root.A).Name("name").Sensitive().Complete(func(context.Context) []string { return []string{"private"} })
	}
	child.declaration = func(c *Command) {
		c.Define("make", "")
		c.Arg(&child.A).Name("name").Complete(func(context.Context) []string { return []string{"public"} })
	}
	a, _, _ := appTestApp(root)
	a.Add(child)
	got, err := a.Complete(t.Context(), []string{"make", ""})
	if err != nil || !reflect.DeepEqual(got, []string{"public"}) {
		t.Fatalf("positional suggestions = %v, %v", got, err)
	}
	got, err = a.Complete(t.Context(), []string{"make", "--name", ""})
	if err != nil || len(got) != 0 {
		t.Fatalf("sensitive suggestions = %v, %v", got, err)
	}
}

// TestCompletionDuringRun prevents callbacks from accessing fields while their command is active.
func TestCompletionDuringRun(t *testing.T) {
	root := &appTestCommand{}
	a, _, _ := appTestApp(root)
	root.execute = func(*Command) error {
		if _, err := a.Complete(t.Context(), nil); !errors.Is(err, ErrBusy) {
			t.Errorf("completion while running = %v", err)
		}
		return nil
	}
	if err := a.Run(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Complete(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled completion = %v", err)
	}
}

// TestCompletionSameName exercises the shell protocol for both registration orders.
func TestCompletionSameName(t *testing.T) {
	for _, flagFirst := range []bool{false, true} {
		child := &appTestCommand{}
		child.declaration = func(c *Command) {
			c.Define("make:command", "")
			c.Alias("make")
			flag := func() {
				c.Flag(&child.A).Name("name").Short('n').Alias("override").Complete(func(context.Context) []string { return []string{"flag"} })
			}
			if flagFirst {
				flag()
			}
			c.Arg(&child.B).Name("name").Complete(func(context.Context) []string { return []string{"argument"} })
			if !flagFirst {
				flag()
			}
		}
		a, out, _ := appTestApp(nil)
		a.Add(child)
		for _, test := range []struct {
			words []string
			want  string
		}{
			{[]string{"make", ""}, "argument"},
			{[]string{"make:command", "--name", ""}, "flag"},
			{[]string{"make", "--override=f"}, "--override=flag"},
			{[]string{"make", "-n", "f"}, "flag"},
			{[]string{"make", "--name", "example", "a"}, "argument"},
			{[]string{"make", "example", "--name", ""}, "flag"},
		} {
			out.Reset()
			if err := a.Run(t.Context(), append([]string{"__complete"}, test.words...)); err != nil || out.String() != test.want+"\n" {
				t.Fatalf("flag first %t, words %v: %q, %v", flagFirst, test.words, out, err)
			}
		}
	}
}

// FuzzCompletionPrivacy checks that no input spelling can trigger a private value callback.
func FuzzCompletionPrivacy(f *testing.F) {
	for _, seed := range []string{"", "--name ", "--name=", "-n ", "--hidden ", "-- ", "-vn ", "--name v ", "--override="} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 512 {
			return
		}
		root := &appTestCommand{}
		root.declaration = func(c *Command) {
			private := func(context.Context) []string { t.Fatal("private completion called"); return nil }
			c.Flag(&root.A).Name("name").Short('n').Alias("override").Sensitive().Complete(private)
			c.Flag(&root.Tail).Name("hidden").Hidden().Complete(private)
			c.Flag(&root.Enabled).Short('v')
			c.Arg(&root.B).Name("name").In("public")
		}
		a, _, _ := appTestApp(root)
		if _, err := a.Complete(t.Context(), strings.Split(line, " ")); err != nil {
			t.Fatal(err)
		}
	})
}
