// Command help replaces the built-in help layout with a compact command list.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"goforj.dev/command"
)

// Status reports whether the application is ready.
type Status struct{}

// Define supplies the summary used in custom help.
func (*Status) Define(cmd *command.Command) {
	cmd.Name("status")
	cmd.Summary("Check service health")
}

// Run reports the example service's state.
func (*Status) Run(cmd *command.Command) error {
	_, err := fmt.Fprintln(cmd.Stdout(), "Ready")
	return err
}

// main installs a renderer that can also be used in tests with a buffer.
func main() {
	app := command.New("shop")
	app.Add(&Status{})
	app.HelpFunc(func(w io.Writer, h command.Help) error {
		if len(h.Commands) == 0 {
			_, err := fmt.Fprintf(w, "%s  %s\n", h.Path, h.Summary)
			return err
		}
		for _, child := range h.Commands {
			if !child.Hidden {
				if _, err := fmt.Fprintf(w, "%-16s %s\n", child.Name, child.Summary); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err := app.Run(context.Background(), os.Args[1:]); err != nil {
		_ = app.PrintError(err)
		os.Exit(1)
	}
}
