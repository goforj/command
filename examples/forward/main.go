// Command forward previews the arguments a wrapper would pass to another program.
package main

import (
	"context"
	"fmt"
	"os"

	"goforj.dev/command"
)

// Forward previews the argument list for another program.
type Forward struct {
	Args []string
}

// Define leaves the trailing arguments for the target program.
func (c *Forward) Define(cmd *command.Command) {
	cmd.Name("forward")
	cmd.Arg(&c.Args).Passthrough()
}

// Run prints the arguments without executing the program.
func (c *Forward) Run() error {
	fmt.Println(c.Args)
	return nil
}

// main keeps the shop flags separate from the target program's flags.
func main() {
	app := command.New("shop")
	app.Add(&Forward{})
	if err := app.Run(context.Background(), os.Args[1:]); err != nil {
		_ = app.PrintError(err)
		os.Exit(1)
	}
}
