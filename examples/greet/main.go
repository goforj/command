// Command greet prints a greeting for one person.
package main

import (
	"context"
	"fmt"
	"os"

	"goforj.dev/command"
)

// Greeting binds the recipient and an optional greeting.
type Greeting struct {
	Name    string
	Message string
}

// Define keeps each flag beside its destination field.
func (g *Greeting) Define(cmd *command.Command) {
	cmd.Name("greet").Summary("Greet someone")
	cmd.Arg(&g.Name)
	cmd.Flag(&g.Message).Short('m').Default("Hello")
}

// Run uses the values after parsing succeeds.
func (g *Greeting) Run() error {
	fmt.Printf("%s, %s!\n", g.Message, g.Name)
	return nil
}

// main handles errors at the process boundary.
func main() {
	app := command.New("greet")
	app.Root(&Greeting{})
	if err := app.Run(context.Background(), os.Args[1:]); err != nil {
		_ = app.PrintError(err)
		os.Exit(1)
	}
}
