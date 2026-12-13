package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fieldMode string
type fieldReceiver struct {
	File      string
	Workers   int
	Wait      time.Duration
	APIKey    string
	HTTP2Port int64
	Mode      fieldMode
	Verbose   int
	DryRun    bool
	Skills    *bool
	Labels    map[string]int
	Tags      []string
	Number    int
	Small     int8
	Custom    struct{ Value int }
	setup     func(*Command)
	run       func(*Command) error
}

// Signature lets each test exercise declarations against the same Go types.
func (r *fieldReceiver) Signature(c *Command) { c.Define("test", "Example"); r.setup(c) }

// Run exposes invocation metadata for assertions after commit.
func (r *fieldReceiver) Run(c *Command) error {
	if r.run != nil {
		return r.run(c)
	}
	return nil
}

// TestFieldBinding covers typed defaults, explicit zero values and composite inputs.
func TestFieldBinding(t *testing.T) {
	var r fieldReceiver
	r.setup = func(c *Command) {
		c.Arg(&r.File).Required().Help("Input")
		c.Flag(&r.Workers).Default(4).Env("WORKERS").Short('w').Placeholder("N")
		c.Flag(&r.Mode).Default("slow").In("fast", "slow")
		c.Flag(&r.Wait).Default(time.Second)
		c.Flag(&r.APIKey).Default("secret").Sensitive().In("secret", "token")
		c.Flag(&r.HTTP2Port).Alias("port")
		c.Flag(&r.Verbose).Counter().Short('v')
		c.Flag(&r.DryRun).Default(true).Negatable()
		c.Flag(&r.Skills)
		c.Flag(&r.Labels)
		c.Flag(&r.Tags).Name("tag").Separator('|').Short('t')
		c.Flag(&r.Number).Deprecated("use workers").Hidden()
		c.Flag(&r.Small).DefaultFunc(func() int8 { return 12 })
		c.Flag(&r.Custom).Parse(func(s string) (struct{ Value int }, error) {
			v, err := strconv.Atoi(s)
			return struct{ Value int }{v}, err
		})
	}
	var out bytes.Buffer
	a := New("test")
	a.Root(&r)
	a.Streams(nil, &out, &out)
	a.LookupEnv(func(string) (string, bool) { return "broken", true })
	ctx := t.Context()
	metadata, err := a.Describe()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(formatValue(metadata), "secret") {
		t.Fatal("sensitive metadata")
	}
	r.run = func(c *Command) error {
		if c.Context() != ctx || !c.Provided(&r.Workers) || c.Source(&r.APIKey) != SourceDefault || c.Source("foreign") != SourceUnset || c.Name() != "test" || !slices.Equal(c.Args(), []string{"in"}) {
			t.Fatal("invocation state")
		}
		return c.PrintHelp()
	}
	args := []string{"in", "-vvw0", "--wait=2s", "--http-2-port=7000", "--mode=fast", "--skills=false", "--no-dry-run", "--labels=a=1;b=2", "-tx|y", "--tag=z", "--number=5", "--small=4", "--custom=9"}
	if err := a.Run(ctx, args); err != nil {
		t.Fatal(err)
	}
	if r.Workers != 0 || r.Wait != 2*time.Second || r.HTTP2Port != 7000 || r.Verbose != 2 || r.DryRun || r.Mode != "fast" || r.Skills == nil || *r.Skills || r.Labels["b"] != 2 || strings.Join(r.Tags, ",") != "x,y,z" || r.Small != 4 || r.Custom.Value != 9 || r.APIKey != "secret" {
		t.Fatalf("bad inputs %+v", r)
	}
	if strings.Contains(out.String(), "secret") || !strings.Contains(out.String(), "use workers") {
		t.Fatal(out.String())
	}
	for _, input := range []string{"--mode=unknown", "--small=199", "--custom=bad", "--api-key=exposed", "--wait=bad", "--skills=bad", "--labels=bad"} {
		if err := a.Run(ctx, []string{"other", "-w3", input}); err == nil || strings.Contains(err.Error(), "exposed") || r.File != "in" || r.Workers != 0 {
			t.Fatalf("partial or unsafe %s: %v", input, err)
		}
	}
	r.run = nil
	if err := a.Run(ctx, []string{"next", "--workers=6", "--port=8"}); err != nil || r.Skills != nil || r.Verbose != 0 || r.Small != 12 || r.Tags != nil || r.HTTP2Port != 8 {
		t.Fatal(err, r)
	}
}

// TestFieldFile checks the path before writes, including an invalid directory.
func TestFieldFile(t *testing.T) {
	var r fieldReceiver
	r.setup = func(c *Command) { c.Arg(&r.File).ExistingFile() }
	a := New("test")
	a.Root(&r)
	dir := t.TempDir()
	file := filepath.Join(dir, "data")
	for _, bad := range []string{dir, file} {
		if err := a.Run(t.Context(), []string{bad}); err == nil {
			t.Fatal(bad)
		}
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(t.Context(), []string{file}); err != nil || r.File != file {
		t.Fatal(err, r.File)
	}
}

// TestFieldDefaults ensures mutable inputs don't survive into a subsequent invocation.
func TestFieldDefaults(t *testing.T) {
	var r fieldReceiver
	v := true
	r.setup = func(c *Command) {
		c.Flag(&r.Tags).Default([]string{"a"})
		c.Flag(&r.Labels).Default(map[string]int{"a": 1})
		c.Flag(&r.Skills).Default(&v)
		c.Flag(&r.Mode).Default("slow")
	}
	a := New("test")
	a.Root(&r)
	for range 2 {
		if err := a.Run(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		if !*r.Skills || r.Tags[0] != "a" || r.Labels["a"] != 1 {
			t.Fatal("retained mutable input")
		}
		*r.Skills = false
		r.Labels["a"] = 2
		r.Tags[0] = "b"
	}
	if copyDefault([]int(nil)) != nil || copyDefault(map[string]int(nil)) != nil || copyDefault((*int)(nil)) != nil {
		t.Fatal("typed nil")
	}
}

// TestFieldErrors verifies invalid callbacks fail during declaration.
func TestFieldErrors(t *testing.T) {
	for _, setup := range []func(*Command, *fieldReceiver){
		func(c *Command, r *fieldReceiver) { c.Flag(&r.Workers).Parse(nil) },
		func(c *Command, r *fieldReceiver) { c.Flag(&r.Workers).Validate(nil) },
		func(c *Command, r *fieldReceiver) { c.Flag(&r.Workers).DefaultFunc(nil) },
		func(c *Command, r *fieldReceiver) { c.Flag(&r.Workers).Name("version") },
		func(c *Command, r *fieldReceiver) { c.Flag(new(int)) },
	} {
		var r fieldReceiver
		r.setup = func(c *Command) { setup(c, &r) }
		a := New("tool")
		a.Add(&r)
		a.Version("1")
		if err := a.Validate(); err == nil {
			t.Fatal("accepted bad field")
		}
	}
}

// TestFieldPrecedence checks that lower-priority sources are never parsed.
func TestFieldPrecedence(t *testing.T) {
	var r fieldReceiver
	r.setup = func(c *Command) { c.Flag(&r.Workers).Default(4).Env("WORKERS") }
	a := New("test")
	a.Root(&r)
	var source Source
	r.run = func(c *Command) error { source = c.Source(&r.Workers); return nil }
	config, env := "", ""
	a.Resolve(func(path, name string) (string, bool) {
		if path != "test" || name != "workers" {
			t.Fatal(path, name)
		}
		return config, config != ""
	})
	a.LookupEnv(func(string) (string, bool) { return env, env != "" })
	for _, tc := range []struct {
		config, env string
		args        []string
		source      Source
		value       int
	}{
		{"", "", nil, SourceDefault, 4}, {"3", "", nil, SourceConfig, 3}, {"bad", "2", nil, SourceEnv, 2}, {"bad", "bad", []string{"--workers=0"}, SourceCLI, 0},
	} {
		config, env = tc.config, tc.env
		if err := a.Run(t.Context(), tc.args); err != nil || source != tc.source || r.Workers != tc.value {
			t.Fatal(tc, err, source, r.Workers)
		}
	}
}

// TestFieldCompletion verifies invocation-scoped value generation and help customization.
func TestFieldCompletion(t *testing.T) {
	r := new(fieldReceiver)
	r.setup = func(c *Command) {
		c.Flag(&r.Mode).Complete(func(context.Context) []string { return []string{"fast", "slow"} })
	}
	a := New("tool")
	a.Add(r)
	got, err := a.Complete(t.Context(), []string{"test", "--mode", "f"})
	if err != nil || !reflect.DeepEqual(got, []string{"fast"}) {
		t.Fatal(got, err)
	}
	fail := errors.New("render")
	a.HelpFunc(func(_ io.Writer, h Help) error {
		if h.Path != "tool test" || len(h.Flags) != 2 {
			t.Fatal(h)
		}
		return fail
	})
	if err := a.Run(t.Context(), []string{"test", "--help"}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
}

// TestFieldSingleAlias keeps parsing, completion and usage in agreement.
func TestFieldSingleAlias(t *testing.T) {
	var r fieldReceiver
	r.setup = func(c *Command) { c.Flag(&r.Mode).Alias("m").In("slow", "fast") }
	a := New("test")
	a.Root(&r)
	var out bytes.Buffer
	a.Streams(nil, &out, &out)
	if err := a.Run(t.Context(), []string{"-mfast"}); err != nil || r.Mode != "fast" {
		t.Fatal(err)
	}
	got, e := a.Complete(t.Context(), []string{"-m", "s"})
	if e != nil || !slices.Equal(got, []string{"slow"}) {
		t.Fatal(got, e)
	}
	got, e = a.Complete(t.Context(), []string{"-m"})
	if e != nil || !slices.Equal(got, []string{"-m"}) {
		t.Fatal(got, e)
	}
	if err := a.Run(t.Context(), []string{"-h"}); err != nil || !strings.Contains(out.String(), "--mode, -m") {
		t.Fatal(err, out.String())
	}
}

type recursiveGroup struct{ depth int }

// Signature recreates a faulty group that never reaches a leaf.
func (r *recursiveGroup) Signature(c *Command) {
	c.Define("group", "")
	c.Add(&recursiveGroup{depth: r.depth + 1})
}

// TestInvalidTrees bounds malformed registration before executing a command.
func TestInvalidTrees(t *testing.T) {
	a := New("test")
	a.Factory[*fieldReceiver](nil)
	if err := a.Validate(); err == nil {
		t.Fatal("nil factory")
	}
	a = New("test")
	a.Add(&recursiveGroup{})
	if err := a.Validate(); err == nil || !strings.Contains(err.Error(), "128") {
		t.Fatal(err)
	}
	var r fieldReceiver
	r.setup = func(c *Command) { c.Arg(&r.Tags).Passthrough().Separator(',') }
	a = New("test")
	a.Root(&r)
	if err := a.Validate(); err == nil {
		t.Fatal("split passthrough")
	}
}

// TestFieldPathDefault ensures relative defaults use the same rules as explicit paths.
func TestFieldPathDefault(t *testing.T) {
	var r fieldReceiver
	r.setup = func(c *Command) { c.Flag(&r.File).Default(".").Path() }
	a := New("test")
	a.Root(&r)
	want, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Run(t.Context(), nil); err != nil || r.File != want {
		t.Fatal(err, r.File)
	}
}

// TestCancellationDuringResolution protects the commit boundary for slow resolvers.
func TestCancellationDuringResolution(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := fieldReceiver{Workers: 2}
	r.setup = func(c *Command) { c.Flag(&r.Workers).DefaultFunc(func() int { cancel(); return 5 }) }
	a := New("test")
	a.Root(&r)
	if err := a.Run(ctx, nil); err != context.Canceled || r.Workers != 2 {
		t.Fatal(err, r.Workers)
	}
}
