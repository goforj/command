package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type parseTestCommand struct {
	Text        string
	Other       string
	Number      int
	Bool        bool
	Extra       bool
	Count       int
	ArgsValue   []string
	First       string
	Configure   func(*Command, *parseTestCommand)
	Execute     func(*Command) error
	CommandName string
	Calls       int
	Sources     []Source
	SeenArgs    []string
	SeenPath    string
}

// Define permits each test to declare its grammar through the public API.
func (p *parseTestCommand) Define(c *Command) {
	name := p.CommandName
	if name == "" {
		name = "tool"
	}
	c.Name(name)
	c.Summary("test command")
	if p.Configure != nil {
		p.Configure(c, p)
	}
}

// Run records observable parsing results before optional handler behavior.
func (p *parseTestCommand) Run(c *Command) error {
	p.Calls++
	p.SeenArgs = c.Args()
	p.SeenPath = c.Path()
	p.Sources = []Source{c.Source(&p.Text), c.Source(&p.Number), c.Source(&p.Bool)}
	if p.Execute != nil {
		return p.Execute(c)
	}
	return nil
}

type parseTestGroup struct{ Children []Definition }

// Define supplies a root whose default behavior is displaying help.
func (p *parseTestGroup) Define(c *Command) { c.Name("tool"); c.Summary("group"); c.Add(p.Children...) }

// parseTestApp isolates process streams and environment from parser tests.
func parseTestApp(root Definition) (*App, *bytes.Buffer, *bytes.Buffer) {
	a := New("tool")
	if root != nil {
		a.Root(root)
	}
	out, diag := new(bytes.Buffer), new(bytes.Buffer)
	a.Streams(strings.NewReader(""), out, diag)
	a.LookupEnv(func(string) (string, bool) { return "", false })
	return a, out, diag
}

// parseTestFlags installs options shared by token-scanning scenarios.
func parseTestFlags(c *Command, p *parseTestCommand) {
	c.Flag(&p.Text).Short('t').Alias("textual")
	c.Flag(&p.Bool).Short('b').Negatable()
	c.Flag(&p.Extra).Short('e')
	c.Flag(&p.Count).Short('v').Counter()
	c.Flag(&p.Number).Short('数')
}

// parseTestRequireError checks public usage diagnostics and exit semantics.
func parseTestRequireError(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("got %v, want error containing %q", err, contains)
	}
	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Fatalf("expected UsageError, got %T", err)
	}
	if usage.ExitCode() != 2 || usage.Unwrap() == nil {
		t.Fatalf("invalid usage error: %#v", usage)
	}
}

// TestParseFlags exercises long options, short clusters, aliases, and explicit values.
func TestParseFlags(t *testing.T) {
	cases := []struct {
		args           []string
		text           string
		boolean, extra bool
		count, number  int
	}{
		{[]string{"--text=first", "--textual", "last", "--bool=false"}, "last", false, false, 0, 0},
		{[]string{"-bevvv", "-tattached", "-数=08"}, "attached", true, true, 3, 8},
		{[]string{"--bool", "--no-bool", "--count", "-v", "-t=", "--number=-4"}, "", false, false, 2, -4},
		{[]string{"-b=false", "-e=yes", "-数12", "-t", "-"}, "-", false, true, 0, 12},
	}
	for _, tc := range cases {
		p := &parseTestCommand{Configure: parseTestFlags}
		a, _, _ := parseTestApp(p)
		if err := a.Run(context.Background(), tc.args); err != nil {
			t.Fatal(err)
		}
		if p.Text != tc.text || p.Bool != tc.boolean || p.Extra != tc.extra || p.Count != tc.count || p.Number != tc.number || p.Calls != 1 {
			t.Fatalf("args %q: %+v", tc.args, p)
		}
	}
}

// TestParseTokenErrors verifies failed parsing leaves receivers untouched.
func TestParseTokenErrors(t *testing.T) {
	cases := []struct {
		args     []string
		contains string
	}{
		{[]string{"--text"}, "requires a value"}, {[]string{"--text", "--bool"}, "requires a value"},
		{[]string{"-t"}, "requires a value"}, {[]string{"--no-bool=false"}, "takes no value"},
		{[]string{"--count=2"}, "takes no value"}, {[]string{"-v=2"}, "takes no value"},
		{[]string{"-z"}, "unknown flag"}, {[]string{"-bz"}, "unknown flag"},
		{[]string{"--text=new", "--number=bad"}, "--number:"},
		{[]string{"unexpected"}, "unexpected argument"},
	}
	for _, tc := range cases {
		p := &parseTestCommand{Text: "original", Configure: parseTestFlags}
		a, _, _ := parseTestApp(p)
		parseTestRequireError(t, a.Run(context.Background(), tc.args), tc.contains)
		if p.Text != "original" || p.Calls != 0 {
			t.Fatalf("failed parse changed receiver: %+v", p)
		}
	}
}

// TestParsePositionals distinguishes literal mode and variadic positional values.
func TestParsePositionals(t *testing.T) {
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Arg(&p.First); c.Arg(&p.ArgsValue).Optional() }}
	a, _, _ := parseTestApp(p)
	if err := a.Run(context.Background(), []string{"--", "-first", "--help", "tail"}); err != nil {
		t.Fatal(err)
	}
	if p.First != "-first" || !reflect.DeepEqual(p.ArgsValue, []string{"--help", "tail"}) || !reflect.DeepEqual(p.SeenArgs, []string{"-first", "--help", "tail"}) {
		t.Fatalf("%+v", p)
	}
	q := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Arg(&p.First) }}
	b, _, _ := parseTestApp(q)
	parseTestRequireError(t, b.Run(context.Background(), nil), "missing required <first>")
}

// TestParsePassthrough preserves delimiters and unknown delegated options.
func TestParsePassthrough(t *testing.T) {
	for _, args := range [][]string{{"--", "--bool", "tail"}, {"--foreign", "--bool", "tail"}, {"program", "--bool", "--"}, {"--bool", "program", "--foreign"}, {`program`, `a\=b`, `c\\d`, `x,y`, "", `trailing\`}} {
		p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Bool); c.Arg(&p.ArgsValue).Passthrough() }}
		a, _, _ := parseTestApp(p)
		if err := a.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		want := args
		if args[0] == "--bool" {
			want = args[1:]
			if !p.Bool {
				t.Fatal("known flag before tail was lost")
			}
		}
		if !reflect.DeepEqual(p.ArgsValue, want) || !reflect.DeepEqual(p.SeenArgs, want) {
			t.Fatalf("%q: tail %q, Args %q", args, p.ArgsValue, p.SeenArgs)
		}
	}
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Bool).Short('b'); c.Arg(&p.ArgsValue).Passthrough() }}
	a, _, _ := parseTestApp(p)
	parseTestRequireError(t, a.Run(context.Background(), []string{"-bz"}), "unknown flag")
}

// TestParseCommandSelection covers aliases, root fallback, explicit children, and canonical errors.
func TestParseCommandSelection(t *testing.T) {
	for _, args := range [][]string{nil, {"--text=value"}, {"position"}, {"alias", "position"}} {
		child := &parseTestCommand{CommandName: "serve", Configure: func(c *Command, p *parseTestCommand) { c.Alias("alias"); c.Flag(&p.Text); c.Arg(&p.First).Optional() }}
		root := &parseTestGroup{Children: []Definition{child}}
		a, _, _ := parseTestApp(root)
		a.Default("serve")
		if err := a.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if child.Calls != 1 || child.SeenPath != "tool serve" {
			t.Fatalf("%q: %+v", args, child)
		}
	}
	child := &parseTestCommand{CommandName: "serve", Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Text) }}
	a, _, _ := parseTestApp(&parseTestGroup{Children: []Definition{child}})
	parseTestRequireError(t, a.Run(context.Background(), []string{"serv"}), `did you mean "serve"`)
	parseTestRequireError(t, a.Run(context.Background(), []string{"serve", "--text"}), "tool serve:")
}

// TestParseInformation bypasses required inputs and handlers while propagating writer errors.
func TestParseInformation(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"-bh"}, {"--version"}} {
		p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Bool).Short('b'); c.Arg(&p.First) }}
		a, out, _ := parseTestApp(p)
		a.Version("v1.2.3")
		if err := a.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if p.Calls != 0 || out.Len() == 0 {
			t.Fatalf("information request ran handler: %+v", p)
		}
	}
	child := &parseTestCommand{CommandName: "serve"}
	for _, args := range [][]string{nil, {"help", "serve"}} {
		a, out, _ := parseTestApp(&parseTestGroup{Children: []Definition{child}})
		if err := a.Run(context.Background(), args); err != nil || out.Len() == 0 {
			t.Fatalf("%q: %v", args, err)
		}
	}
	sentinel := errors.New("write failed")
	p := &parseTestCommand{}
	a, _, _ := parseTestApp(p)
	a.Version("v1")
	a.Streams(nil, parseTestWriter{sentinel}, io.Discard)
	if err := a.Run(context.Background(), []string{"--version"}); !errors.Is(err, sentinel) {
		t.Fatalf("%v", err)
	}
	a.HelpFunc(func(io.Writer, Help) error { return sentinel })
	if err := a.Run(context.Background(), []string{"--help"}); !errors.Is(err, sentinel) {
		t.Fatalf("%v", err)
	}
}

type parseTestWriter struct{ err error }

// Write simulates an output failure without process streams.
func (w parseTestWriter) Write([]byte) (int, error) { return 0, w.err }

// TestParseSources checks precedence, inherited config paths, and absent values.
func TestParseSources(t *testing.T) {
	for _, winning := range []Source{SourceUnset, SourceDefault, SourceConfig, SourceEnv, SourceCLI} {
		p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) {
			f := c.Flag(&p.Text).Env("TEXT")
			if winning >= SourceDefault {
				f.Default("default")
			}
			c.Flag(&p.Number)
			c.Flag(&p.Bool)
		}}
		a, _, _ := parseTestApp(p)
		a.Resolve(func(path, name string) (string, bool) {
			if path != "tool" {
				t.Fatalf("path %q", path)
			}
			return "config", winning >= SourceConfig && name == "text"
		})
		a.LookupEnv(func(name string) (string, bool) { return "env", winning >= SourceEnv && name == "TEXT" })
		var args []string
		if winning == SourceCLI {
			args = []string{"--text=cli"}
		}
		if err := a.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if p.Sources[0] != winning {
			t.Fatalf("got %v, want %v", p.Sources[0], winning)
		}
	}
	child := &parseTestCommand{CommandName: "child"}
	root := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Text); c.Add(child) }}
	a, _, _ := parseTestApp(root)
	a.Resolve(func(path, name string) (string, bool) {
		if path != "tool" || name != "text" {
			t.Fatalf("got %s %s", path, name)
		}
		return "inherited", true
	})
	if err := a.Run(context.Background(), []string{"child"}); err != nil || root.Text != "inherited" {
		t.Fatalf("%v %+v", err, root)
	}
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Number).Sensitive() }}
	b, _, _ := parseTestApp(p)
	err := b.Run(context.Background(), []string{"--number=secret"})
	parseTestRequireError(t, err, "--number: invalid value")
	if strings.Contains(err.Error(), "secret") {
		t.Fatal("sensitive input leaked")
	}
}

// TestParseDeprecationsAndMiddleware checks ordering and handler-error identity.
func TestParseDeprecationsAndMiddleware(t *testing.T) {
	var order []string
	sentinel := errors.New("handler")
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) {
		c.Deprecated("use new")
		c.Flag(&p.Text).Deprecated("use other")
	}, Execute: func(*Command) error { order = append(order, "handler"); return sentinel }}
	a, _, diag := parseTestApp(p)
	for _, name := range []string{"one", "two"} {
		a.Use(func(next Handler) Handler {
			return func(ctx context.Context, c *Command) error {
				order = append(order, name+" before")
				err := next(ctx, c)
				order = append(order, name+" after")
				return err
			}
		})
	}
	if err := a.Run(context.Background(), []string{"--text=x"}); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"one before", "two before", "handler", "two after", "one after"}) {
		t.Fatal(order)
	}
	if !strings.Contains(diag.String(), "tool is deprecated: use new") || !strings.Contains(diag.String(), "text is deprecated: use other") {
		t.Fatal(diag.String())
	}
}

// TestParseRelations checks explicit-source relations and transactional failures.
func TestParseRelations(t *testing.T) {
	cases := []struct {
		kind string
		args []string
		fail bool
	}{
		{"conflicts", nil, false}, {"conflicts", []string{"--text=x"}, false}, {"conflicts", []string{"--text=x", "--other=y"}, true},
		{"requires", nil, false}, {"requires", []string{"--other=y"}, false}, {"requires", []string{"--text=x"}, true}, {"requires", []string{"--text=x", "--other=y"}, false},
		{"one of", nil, true}, {"one of", []string{"--other=y"}, false}, {"one of", []string{"--text=x", "--other=y"}, true},
	}
	for _, tc := range cases {
		p := &parseTestCommand{Text: "original", Configure: func(c *Command, p *parseTestCommand) {
			c.Flag(&p.Text).Default("default")
			c.Flag(&p.Other)
			switch tc.kind {
			case "conflicts":
				c.Conflicts(&p.Text, &p.Other)
			case "requires":
				c.Requires(&p.Text, &p.Other)
			case "one of":
				c.OneOf(&p.Text, &p.Other)
			}
		}}
		a, _, _ := parseTestApp(p)
		err := a.Run(context.Background(), tc.args)
		if tc.fail {
			parseTestRequireError(t, err, tc.kind)
			if p.Text != "original" {
				t.Fatal("relationship failure committed fields")
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) {
		c.Flag(&p.Text).Env("TEXT")
		c.Flag(&p.Other)
		c.Conflicts(&p.Text, &p.Other)
	}}
	a, _, _ := parseTestApp(p)
	a.LookupEnv(func(string) (string, bool) { return "", true })
	parseTestRequireError(t, a.Run(context.Background(), []string{"--other=y"}), "conflicts")
}

// TestParseRelationDeclarationErrors rejects missing, duplicate, and unregistered references.
func TestParseRelationDeclarationErrors(t *testing.T) {
	for _, kind := range []string{"few", "repeat", "foreign", "value", "nil"} {
		p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) {
			c.Flag(&p.Text)
			switch kind {
			case "few":
				c.Conflicts(&p.Text)
			case "repeat":
				c.Conflicts(&p.Text, &p.Text)
			case "foreign":
				c.Conflicts(&p.Text, new(string))
			case "value":
				c.Conflicts(&p.Text, "value")
			case "nil":
				c.Conflicts(&p.Text, nil)
			}
		}}
		a, _, _ := parseTestApp(p)
		if err := a.Validate(); err == nil {
			t.Fatalf("accepted %s relation", kind)
		}
	}
}

// TestParseUnknownSuggestions excludes hidden names and bounds long-input comparisons.
func TestParseUnknownSuggestions(t *testing.T) {
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) {
		c.Flag(&p.Text).Name("apple")
		c.Flag(&p.Other).Name("apply")
		c.Flag(&p.Bool).Name("secret").Hidden()
		c.Flag(&p.Extra).Name(strings.Repeat("z", 100))
	}}
	a, _, _ := parseTestApp(p)
	parseTestRequireError(t, a.Run(context.Background(), []string{"--appl"}), `did you mean "--apple"`)
	for _, tok := range []string{"--secre", "--" + strings.Repeat("q", 100)} {
		err := a.Run(context.Background(), []string{tok})
		parseTestRequireError(t, err, "unknown flag")
		if strings.Contains(err.Error(), "did you mean") {
			t.Fatal(err)
		}
	}
	hidden := &parseTestCommand{CommandName: "secret", Configure: func(c *Command, p *parseTestCommand) { c.Hidden() }}
	b, _, _ := parseTestApp(&parseTestGroup{Children: []Definition{hidden}})
	err := b.Run(context.Background(), []string{"secre"})
	parseTestRequireError(t, err, "unknown command")
	if strings.Contains(err.Error(), "did you mean") {
		t.Fatal(err)
	}
}

// FuzzParseTokens exercises arbitrary token boundaries without shared receiver state.
func FuzzParseTokens(f *testing.F) {
	for _, seed := range []string{"", "--bool\x00--text=x", "-bevv\x00-tattached", "--\x00--help", "--no-bool=false", "-数12", "-\xff", "--foreign\x00tail", "program\x00a\\=b\x00c\\\\d"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip()
		}
		p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { parseTestFlags(c, p); c.Arg(&p.ArgsValue).Passthrough() }}
		a, _, _ := parseTestApp(p)
		args := strings.Split(input, "\x00")
		err := a.Run(context.Background(), args)
		if err != nil {
			var usage *UsageError
			if !errors.As(err, &usage) {
				t.Fatalf("unexpected error: %v", err)
			}
			if p.Calls != 0 {
				t.Fatal("handler ran on parse failure")
			}
		}
		if p.Calls == 1 && !reflect.DeepEqual(p.ArgsValue, p.SeenArgs) {
			t.Fatalf("forwarded tokens changed: field %q, Args %q", p.ArgsValue, p.SeenArgs)
		}
		if p.Calls > 1 {
			t.Fatalf("handler called %d times", p.Calls)
		}
	})
}

// TestCounterDecoder receives the occurrence count even with a custom integer decoder.
func TestCounterDecoder(t *testing.T) {
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Count).Short('v').Counter().Parse(strconv.Atoi) }}
	a, _, _ := parseTestApp(p)
	if err := a.Run(t.Context(), []string{"-vv", "--count"}); err != nil || p.Count != 3 {
		t.Fatalf("count = %d, %v", p.Count, err)
	}
}

// TestClusteredHelp stops scanning at help just like a standalone -h.
func TestClusteredHelp(t *testing.T) {
	p := &parseTestCommand{Configure: func(c *Command, p *parseTestCommand) { c.Flag(&p.Bool).Short('b') }}
	a, out, _ := parseTestApp(p)
	if err := a.Run(t.Context(), []string{"-bh", "--unknown"}); err != nil || p.Calls != 0 || out.Len() == 0 {
		t.Fatalf("help = %q, calls = %d, %v", out, p.Calls, err)
	}
}
