// Package compatibility tests the public CLI contract against the framework's pinned parser.
package compatibility

import (
	"context"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"goforj.dev/command"
)

type inputs struct {
	File      string        `arg:"" optional:""`
	Workers   int           `default:"4" short:"w" env:"TEST_IMPORT_WORKERS"`
	DryRun    bool          `short:"d"`
	Format    string        `enum:"csv,json" default:"csv"`
	Timeout   time.Duration `default:"30s"`
	Queue     []string      `short:"q"`
	Skills    *bool
	APIKey    string
	HTTP2Port int
}

// Define makes both parsers populate the same fields while command ignores the tags.
func (c *inputs) Define(cmd *command.Command) {
	cmd.Name("users:import")
	cmd.Summary("Import users")
	cmd.Alias("import")
	cmd.Arg(&c.File).Optional()
	cmd.Flag(&c.Workers).Default(4).Short('w').Env("TEST_IMPORT_WORKERS")
	cmd.Flag(&c.DryRun).Short('d')
	cmd.Flag(&c.Format).Default("csv").In("csv", "json")
	cmd.Flag(&c.Timeout).Default(30 * time.Second)
	cmd.Flag(&c.Queue).Short('q')
	cmd.Flag(&c.Skills)
	cmd.Flag(&c.APIKey)
	cmd.Flag(&c.HTTP2Port)
}

// Run leaves parsed values available to the caller.
func (*inputs) Run() error { return nil }

// TestInputs checks public values and success status across repeated invocations.
func TestInputs(t *testing.T) {
	t.Setenv("TEST_IMPORT_WORKERS", "5")
	var old struct {
		Import inputs `cmd:"" name:"users:import" aliases:"import"`
	}
	parser, err := kong.New(&old)
	if err != nil {
		t.Fatal(err)
	}
	var next inputs
	app := command.New("tool")
	app.Add(&next)
	for _, args := range [][]string{
		{"import"}, {"users:import", "users.csv", "--workers=0", "-d"}, {"import", "-dw3", "-qa,b", "--queue", "c", "--skills=false"},
		{"import", "--dry-run", "false"}, {"import", "--dry-run=false"}, {"import", "--workers=-2", "--workers", "0"},
		{"import", "--workers", "-2"}, {"import", "--workers", "7", "--format=bad"}, {"import", "--", "-d"},
		{"import", "--skills", "false"}, {"import", "--queue=a\\,b,c"}, {"import", "--workers=3", "--wat"},
		{"import", "--timeout=500ms", "--format=json", "--skills", "--api-key=key", "--http-2-port", "4000"},
		{"import", "--workers"}, {"import", "a", "b"}, {"import", "--timeout=bad"}, {"import", "--workers", "--dry-run"},
		{"import", "-w8", "--dry-run=no"}, {"import", "--dry-run=yes"}, {"import", "--queue", "one", "two", "--queue", "three"},
		{"import", "--workers=999999999999999999999999"}, {"import", "--workers=-1"}, {"import", "--queue=one,two"},
	} {
		_, a := parser.Parse(args)
		b := app.Run(t.Context(), args)
		if (a == nil) != (b == nil) || a == nil && !reflect.DeepEqual(old.Import, next) {
			t.Errorf("%q: kong %+v (%v), command %+v (%v)", args, old.Import, a, next, b)
		}
	}
}

type forward struct {
	Root string   `default:"."`
	Args []string `arg:"" optional:"" passthrough:""`
}

// Define covers the forwarding contract used by build, run and shell commands.
func (c *forward) Define(cmd *command.Command) {
	cmd.Name("run")
	cmd.Summary("Launch a child")
	cmd.Flag(&c.Root).Default(".")
	cmd.Arg(&c.Args).Passthrough()
}

// Run deliberately avoids invoking a child process.
func (*forward) Run(context.Context) error { return nil }

// TestForward protects opaque process arguments from parent flag parsing.
func TestForward(t *testing.T) {
	var old, next forward
	p, err := kong.New(&old)
	if err != nil {
		t.Fatal(err)
	}
	a := command.New("run")
	a.Root(&next)
	for _, args := range [][]string{nil, {"--root", "here", "--", "--root", "there"}, {"x", "--root", "there"}, {"--unknown", "--root", "there"}, {"--root", "--help"}, {"--", "-c", "select 1"}, {"one", "--", "two"}} {
		_, x := p.Parse(args)
		y := a.Run(t.Context(), args)
		if (x == nil) != (y == nil) || x == nil && !reflect.DeepEqual(old, next) {
			t.Fatalf("%q: kong %+v (%v), command %+v (%v)", args, old, x, next, y)
		}
	}
}

// BenchmarkCommand compares equivalent serial invocations after grammar construction.
func BenchmarkCommand(b *testing.B) {
	args := []string{"import", "users.csv", "-dw3", "-qa,b", "--queue", "c", "--skills=false"}
	b.Setenv("TEST_IMPORT_WORKERS", "5")
	b.Run("kong", func(b *testing.B) {
		var old struct {
			Import inputs `cmd:"" name:"users:import" aliases:"import"`
		}
		p, err := kong.New(&old)
		if err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			c, err := p.Parse(args)
			if err != nil {
				b.Fatal(err)
			}
			if err := c.Run(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("command", func(b *testing.B) {
		a := command.New("tool")
		a.Add(&inputs{})
		a.Streams(nil, io.Discard, io.Discard)
		if err := a.Validate(); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if err := a.Run(b.Context(), args); err != nil {
				b.Fatal(err)
			}
		}
	})
}
