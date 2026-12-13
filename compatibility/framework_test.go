package compatibility

import (
	"reflect"
	"testing"

	"github.com/alecthomas/kong"
	"goforj.dev/command"
)

// migration mirrors the inputs of the preboot migration generator.
type migration struct {
	Name          string `arg:""`
	Connection    string `default:"default"`
	Remove        bool
	DryRun        bool
	Diff          bool
	Open          bool `short:"o"`
	NoOpen        bool
	MakeOpen      string `env:"FORJ_MAKE_OPEN" default:"never" hidden:""`
	EditorCommand string `name:"editor" env:"FORJ_EDITOR" hidden:""`
}

// Define preserves the public editor override and hidden environment flags.
func (c *migration) Define(cmd *command.Command) {
	cmd.Name("make:migration")
	cmd.Summary("Create a migration")
	cmd.Arg(&c.Name)
	cmd.Flag(&c.Connection).Default("default")
	cmd.Flag(&c.Remove)
	cmd.Flag(&c.DryRun)
	cmd.Flag(&c.Diff)
	cmd.Flag(&c.Open).Short('o')
	cmd.Flag(&c.NoOpen)
	cmd.Flag(&c.MakeOpen).Env("FORJ_MAKE_OPEN").Default("never").Hidden()
	cmd.Flag(&c.EditorCommand).Name("editor").Env("FORJ_EDITOR").Hidden()
}

// Run leaves the filesystem untouched.
func (*migration) Run() error { return nil }

type worker struct {
	Queues      []string `name:"queue" short:"q"`
	MetricsPort string
}

// Define preserves the singular public spelling on a repeated field.
func (c *worker) Define(cmd *command.Command) {
	cmd.Name("queue:work")
	cmd.Summary("Run queue workers")
	cmd.Alias("worker")
	cmd.Flag(&c.Queues).Name("queue").Short('q')
	cmd.Flag(&c.MetricsPort)
}

// Run leaves parsed settings available for assertions.
func (*worker) Run() error { return nil }

type install struct {
	Agent                   []string
	AllAgents               bool
	Guidelines, Skills, MCP *bool
	NoInteraction, DryRun   bool
}

// Define distinguishes missing, explicitly disabled and enabled installation options.
func (c *install) Define(cmd *command.Command) {
	cmd.Name("atlas:install")
	cmd.Summary("Install agent integration")
	cmd.Flag(&c.Agent)
	cmd.Flag(&c.AllAgents)
	cmd.Flag(&c.Guidelines)
	cmd.Flag(&c.Skills)
	cmd.Flag(&c.MCP)
	cmd.Flag(&c.NoInteraction)
	cmd.Flag(&c.DryRun)
}

// Run avoids modifying agent configuration.
func (*install) Run() error { return nil }

// TestFramework compares fresh receivers to avoid relying on unselected sibling state.
func TestFramework(t *testing.T) {
	t.Setenv("FORJ_EDITOR", "editor")
	t.Setenv("FORJ_MAKE_OPEN", "always")
	type commands struct {
		Make    migration `cmd:"" name:"make:migration"`
		Worker  worker    `cmd:"" name:"queue:work" aliases:"worker"`
		Install install   `cmd:"" name:"atlas:install"`
	}
	for _, args := range [][]string{
		{"make:migration", "create_users"}, {"make:migration", "--connection=billing", "create_users", "--dry-run", "-o", "--editor=code"},
		{"make:migration", "--diff"}, {"make:migration", "create_users", "--no-open", "--remove"},
		{"worker", "-qfast", "--queue", "slow,other"}, {"queue:work", "--metrics-port", "9090"}, {"worker", "--queues=bad"},
		{"atlas:install", "--agent=codex", "--agent", "claude", "--skills=false", "--guidelines", "--mcp=true"},
		{"atlas:install", "--all-agents", "--no-interaction", "--dry-run"}, {"atlas:install", "--skills=no", "--mcp=invalid"},
	} {
		t.Run(args[0], func(t *testing.T) {
			var old, next commands
			p, err := kong.New(&old)
			if err != nil {
				t.Fatal(err)
			}
			a := command.New("forj")
			a.Add(&next.Make, &next.Worker, &next.Install)
			_, x := p.Parse(args)
			y := a.Run(t.Context(), args)
			// Kong resets all siblings. Only the selected receiver belongs to this invocation.
			var before, after any
			switch args[0] {
			case "make:migration":
				before, after = old.Make, next.Make
			case "worker", "queue:work":
				before, after = old.Worker, next.Worker
			case "atlas:install":
				before, after = old.Install, next.Install
			}
			if (x == nil) != (y == nil) || x == nil && !reflect.DeepEqual(before, after) {
				t.Fatalf("%v: kong %+v %v, command %+v %v", args, old, x, next, y)
			}
		})
	}
}
