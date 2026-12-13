package main

import (
	"context"
	"errors"
	"fmt"

	"goforj.dev/command"
)

// Example_errors distinguishes a usage error from a failed export.
func Example_errors() {
	app := command.New("shop")
	app.Add(&Export{})

	args := []string{"export", "--file", "report.csv", "--limit", "0"}
	err := app.Run(context.Background(), args)
	var usage *command.UsageError
	if errors.As(err, &usage) {
		fmt.Println(usage)
		fmt.Println("Exit code", usage.ExitCode())
	}
	// Output:
	// shop export: --limit: limit must be positive
	// Exit code 2
}

// Example_completion asks for suggestions without running the export.
func Example_completion() {
	app := command.New("shop")
	app.Add(&Export{})

	words := []string{"export", "--columns", "e"}
	values, err := app.Complete(context.Background(), words)
	if err != nil {
		panic(err)
	}
	fmt.Println(values)
	// Output:
	// [email]
}
