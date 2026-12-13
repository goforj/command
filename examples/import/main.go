// Command import demonstrates a CLI that can preview a batch job.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"goforj.dev/command"
)

// Import holds only the inputs needed for one preview.
type Import struct {
	File      string
	BatchSize int
	Workers   int
	Timeout   time.Duration
	Format    string
	Tags      []string
	DryRun    bool
}

// Define keeps the public options beside the fields they populate.
func (c *Import) Define(cmd *command.Command) {
	cmd.Name("users:import")
	cmd.Summary("Preview a user import")
	cmd.Alias("import")
	cmd.Example("Preview a file", "shop import users.csv --dry-run")

	cmd.Arg(&c.File).Required().Help("File to import")

	cmd.Flag(&c.BatchSize).Default(500).Short('b').Help("Users per batch")
	cmd.Flag(&c.Workers).Default(4).Short('w').Env("IMPORT_WORKERS")
	cmd.Flag(&c.Timeout).Default(30 * time.Second)
	cmd.Flag(&c.Format).Default("csv").In("csv", "json")
	cmd.Flag(&c.Tags).Short('t')
	cmd.Flag(&c.DryRun).Help("Preview without saving")
}

// Run writes through the invocation so a caller can capture the preview.
func (c *Import) Run(cmd *command.Command) error {
	_, err := fmt.Fprintf(cmd.Stdout(), "%s (%s) with %d workers, batch size %d, timeout %s, tags %v, dry run %t\n",
		c.File, c.Format, c.Workers, c.BatchSize, c.Timeout, c.Tags, c.DryRun)
	return err
}

// main leaves process exit policy with the executable.
func main() {
	app := command.New("shop")
	app.Add(&Import{})
	if err := app.Run(context.Background(), os.Args[1:]); err != nil {
		_ = app.PrintError(err)
		os.Exit(1)
	}
}
