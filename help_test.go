package command

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

// TestHelpRender exercises rich help and protects sensitive and hidden metadata.
func TestHelpRender(t *testing.T) {
	help := Help{Name: "tool", Path: "tool serve", Description: "Serve the application.\nUse a local configuration.", Deprecated: "use start", Aliases: []string{"s", "server"}, Commands: []Help{
		{Name: "start", Summary: "Start the server", Aliases: []string{"up"}},
		{Name: "stop", Group: "Server", Summary: "Stop the server", Deprecated: "use halt"},
		{Name: "halt", Group: "Server"},
		{Name: "secret", Hidden: true},
	}, Flags: []Input{
		{Name: "port", Short: 'p', Aliases: []string{"listen"}, Help: "Listen on this port", Placeholder: "number", HasDefault: true, Default: "8080", Env: "PORT", Required: true, Choices: []string{"8080", "9090"}},
		{Name: "token", Sensitive: true, HasDefault: true, Default: "secret-token", Env: "TOKEN", Deprecated: "use credentials"},
		{Name: "quiet", Bool: true},
		{Name: "hidden-flag", Hidden: true},
	}, Args: []Input{{Name: "config", Required: true}, {Name: "files", Placeholder: "path", Variadic: true, Passthrough: true}, {Name: "hidden-arg", Hidden: true}}, Examples: []Example{{Description: "Start locally", Command: "tool serve --port 8080\n  --quiet"}, {Command: "tool serve config"}}}
	before := help.Flags[0].Default
	var out bytes.Buffer
	options := HelpOptions{ShowDefaults: true, ShowEnv: true, ShowAliases: true, ShowExamples: true, Width: 100}
	if err := options.Render(&out, help); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Serve the application.", "Use a local configuration.", "Deprecated: use start", "tool serve [flags] <config> -- [path...] <command>", "Aliases:\n  s, server", "Commands:", "start (up)", "Server:", "deprecated: use halt", "Arguments:", "Flags:", "-p, --port, --listen <number>", "required, choices: 8080, 9090, default: 8080, env: PORT", "env: TOKEN, deprecated: use credentials", "--quiet", "Examples:", "  tool serve --port 8080\n    --quiet", "tool serve config"} {
		if !strings.Contains(out.String(), want) && !strings.Contains(strings.Join(strings.Fields(out.String()), " "), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
	for _, hidden := range []string{"secret-token", "hidden-flag", "hidden-arg", "secret\n"} {
		if strings.Contains(out.String(), hidden) {
			t.Errorf("exposed %q", hidden)
		}
	}
	if help.Flags[0].Default != before {
		t.Fatal("mutated help")
	}
}

// TestHelpMinimal fixes the zero-option rendering contract.
func TestHelpMinimal(t *testing.T) {
	var out bytes.Buffer
	if err := (HelpOptions{}).Render(&out, Help{Name: "tool", Summary: "A useful tool."}); err != nil {
		t.Fatal(err)
	}
	want := "A useful tool.\n\nUsage:\n  tool\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

// TestHelpCompact verifies optional content and section spacing.
func TestHelpCompact(t *testing.T) {
	help := Help{Name: "tool", Summary: "Summary", Aliases: []string{"alias"}, Flags: []Input{{Name: "verbose", Bool: true, HasDefault: true, Default: "true", Env: "VERBOSE", Aliases: []string{"loud"}}}, Examples: []Example{{Command: "example"}}}
	var out bytes.Buffer
	if err := (HelpOptions{Compact: true}).Render(&out, help); err != nil {
		t.Fatal(err)
	}
	want := "Summary\nUsage:\n  tool [flags]\nFlags:\n  --verbose\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
	out.Reset()
	if err := (HelpOptions{Compact: true, ShowExamples: true}).Render(&out, Help{Examples: []Example{{Command: "one"}, {Command: "two"}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\n\n") {
		t.Fatalf("unexpected blank lines: %q", out.String())
	}
}

// TestHelpHiddenInputs verifies hidden entries do not change usage.
func TestHelpHiddenInputs(t *testing.T) {
	var out bytes.Buffer
	help := Help{Name: "tool", Flags: []Input{{Name: "hidden", Hidden: true}}, Args: []Input{{Name: "hidden", Hidden: true}}, Commands: []Help{{Name: "hidden", Hidden: true}}}
	if err := (HelpOptions{}).Render(&out, help); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Usage:\n  tool\n" {
		t.Fatal(out.String())
	}
}

// TestInputDescription verifies explicit empty defaults and omitted metadata.
func TestInputDescription(t *testing.T) {
	cases := []struct {
		options HelpOptions
		input   Input
		want    string
	}{
		{HelpOptions{ShowDefaults: true}, Input{HasDefault: true}, `default: ""`},
		{HelpOptions{ShowDefaults: true}, Input{Default: "untracked"}, ""},
		{HelpOptions{ShowDefaults: true}, Input{Sensitive: true, HasDefault: true, Default: "secret"}, ""},
		{HelpOptions{}, Input{Help: "Choose", Choices: []string{"a", "b"}}, "Choose (choices: a, b)"},
	}
	for _, tc := range cases {
		if got := tc.options.inputDescription(tc.input); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

// TestInputLabel covers positional and boolean flag spelling.
func TestInputLabel(t *testing.T) {
	cases := []struct {
		input         Input
		flag, aliases bool
		want          string
	}{
		{Input{Name: "file"}, false, false, "file"},
		{Input{Name: "files", Placeholder: "path", Variadic: true}, false, false, "path..."},
		{Input{Name: "quiet", Short: 'q', Bool: true}, true, false, "-q, --quiet"},
		{Input{Name: "port", Aliases: []string{"listen"}}, true, true, "--port, --listen <value>"},
	}
	for _, tc := range cases {
		if got := inputLabel(tc.input, tc.flag, tc.aliases); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

// TestHelpWrapping exercises aligned and stacked layout with Unicode text.
func TestHelpWrapping(t *testing.T) {
	var out bytes.Buffer
	writeHelpRows(&out, []helpRow{{"短", "one two three four five six"}, {"b", ""}}, 24)
	want := "  短  one two three four\n     five six\n  b\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
	out.Reset()
	writeHelpRows(&out, []helpRow{{"--a-long-option", "one two three four"}}, 20)
	if out.String() != "  --a-long-option\n    one two three\n    four\n" {
		t.Fatal(out.String())
	}
	out.Reset()
	writeWrapped(&out, "éé éé éé\n\nlongunbrokenword", "  ", "  ", 7)
	if out.String() != "  éé éé\n  éé\n\n  longunbrokenword\n" {
		t.Fatalf("unexpected wrapping %q", out.String())
	}
	out.Reset()
	writeWrapped(&out, "a b", "", "", 1)
	if out.String() != "a\nb\n" {
		t.Fatal(out.String())
	}
}

// helpTestWriter simulates output failures without depending on filesystem state.
type helpTestWriter struct {
	err   error
	short bool
}

// Write returns the configured failure or a deliberately incomplete write.
func (w helpTestWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.short {
		return len(p) - 1, nil
	}
	return len(p), nil
}

// TestHelpWriterErrors verifies both writer errors and short writes propagate.
func TestHelpWriterErrors(t *testing.T) {
	failure := errors.New("destination failed")
	if err := (HelpOptions{}).Render(helpTestWriter{err: failure}, Help{}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := (HelpOptions{}).Render(helpTestWriter{short: true}, Help{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	if _, err := (helpTestWriter{}).Write(nil); err != nil {
		t.Fatal(err)
	}
}

// TestHelpFunc verifies function renderers receive the original model and writer.
func TestHelpFunc(t *testing.T) {
	expected := Help{Name: "custom", Aliases: []string{"c"}}
	failure := errors.New("custom failure")
	var out bytes.Buffer
	var renderer HelpRenderer = HelpFunc(func(w io.Writer, help Help) error {
		if w != &out || !reflect.DeepEqual(help, expected) {
			t.Fatal("incorrect adapter arguments")
		}
		return failure
	})
	if err := renderer.Render(&out, expected); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

// TestMetadataChain ensures every setter keeps the same command and its earlier declarations.
func TestMetadataChain(t *testing.T) {
	cmd := &Command{}
	got := cmd.Name("users:import").Summary("Import users").
		Alias("import").Group("Users").Description("Read a CSV file.").
		Example("Import a file", "shop users:import users.csv").
		Deprecated("Use users:sync").Hidden()
	want := Help{
		Name: "users:import", Summary: "Import users", Aliases: []string{"import"},
		Group: "Users", Description: "Read a CSV file.", Hidden: true, Deprecated: "Use users:sync",
		Examples: []Example{{Description: "Import a file", Command: "shop users:import users.csv"}},
	}
	if got != cmd || !reflect.DeepEqual(cmd.meta, want) {
		t.Fatalf("chain returned %p, want %p with metadata %+v, got %+v", got, cmd, want, cmd.meta)
	}
}
