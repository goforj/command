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
	cmd.Name("users:import").Summary("Preview a user import")
	cmd.Alias("import")
	cmd.Example("Preview a file", "shop import users.csv --dry-run")

	cmd.Arg(&c.File).Help("File to import")

	cmd.Flag(&c.BatchSize).Default(500).Short('b').Help("Users per batch")
	cmd.Flag(&c.Workers).Default(4).Short('w').Env("IMPORT_WORKERS")
	cmd.Flag(&c.Timeout).Default(30 * time.Second)
	cmd.Flag(&c.Format).Default("csv").In("csv", "json")
	cmd.Flag(&c.Tags).Name("tag").Alias("tags").Short('t')
	cmd.Flag(&c.DryRun).Help("Preview without saving")
}

// Run writes through the invocation so a caller can capture the preview.
func (c *Import) Run(cmd *command.Command) error {
	_, err := fmt.Fprintf(cmd.Stdout(), "%s with %d workers, tags %v\n", c.File, c.Workers, c.Tags)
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
