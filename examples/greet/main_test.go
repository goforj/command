package main

import (
	"context"

	"goforj.dev/command"
)

// Example_help checks the built-in layout for the same command as the quick start.
func Example_help() {
	app := command.New("greet")
	app.Root(&Greeting{})
	if err := app.Run(context.Background(), []string{"--help"}); err != nil {
		panic(err)
	}
	// Output:
	// Greet someone
	//
	// Usage:
	//   greet [flags] <name>
	//
	// Arguments:
	//   name  required
	//
	// Flags:
	//   -h, --help             Show help
	//   -m, --message <value>  default: Hello
}

// Example_default checks the greeting when the user omits the flag.
func Example_default() {
	app := command.New("greet")
	app.Root(&Greeting{})
	if err := app.Run(context.Background(), []string{"Ada"}); err != nil {
		panic(err)
	}
	// Output:
	// Hello, Ada!
}
