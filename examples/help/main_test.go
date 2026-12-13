package main

import (
	"context"
	"fmt"

	"goforj.dev/command"
)

// Services groups commands that inspect the shop.
type Services struct{}

// Define makes status available as shop services status.
func (*Services) Define(cmd *command.Command) {
	cmd.Name("services").Summary("Inspect services")
	cmd.Add(&Status{})
}

// Example_nested runs a command through its parent.
func Example_nested() {
	app := command.New("shop")
	app.Add(&Services{})
	app.Version("1.0.0")

	args := []string{"services", "status"}
	if err := app.Run(context.Background(), args); err != nil {
		panic(err)
	}
	// Output:
	// Ready
}

// Example_defaultCommand runs status when no subcommand is supplied.
func Example_defaultCommand() {
	app := command.New("shop")
	app.Add(&Status{})
	app.Default("status")

	if err := app.Run(context.Background(), nil); err != nil {
		panic(err)
	}
	// Output:
	// Ready
}

// Example_describe shows how tools inspect commands without running handlers.
func Example_describe() {
	app := command.New("shop")
	app.Factory(func() *Status { return &Status{} })

	help, err := app.Describe()
	if err != nil {
		panic(err)
	}
	for _, child := range help.Commands {
		fmt.Println(child.Path, child.Summary)
	}
	fmt.Println(help.Complete([]string{"st"}))
	// Output:
	// shop status Check service health
	// [status]
}
