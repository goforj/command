package main

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"goforj.dev/command"
)

// Example_sources shows how an explicit flag overrides the environment.
func Example_sources() {
	app := command.New("shop")
	app.Add(&Import{})
	workers := ""
	app.LookupEnv(func(key string) (string, bool) {
		return workers, key == "IMPORT_WORKERS" && workers != ""
	})
	app.Resolve(func(path, name string) (string, bool) {
		return "2", path == "shop users:import" && name == "workers"
	})

	ctx := context.Background()
	run := func(extra ...string) {
		args := append([]string{"import", "users.csv"}, extra...)
		if err := app.Run(ctx, args); err != nil {
			panic(err)
		}
	}
	run() // users.csv with 2 workers, tags []
	workers = "6"
	run()      // users.csv with 6 workers, tags []
	run("-w8") // users.csv with 8 workers, tags []
	// Output:
	// users.csv with 2 workers, tags []
	// users.csv with 6 workers, tags []
	// users.csv with 8 workers, tags []
}

// Example_streams captures output without replacing process streams.
func Example_streams() {
	var out bytes.Buffer
	app := command.New("shop")
	app.Add(&Import{})
	app.Streams(nil, &out, io.Discard)

	args := []string{"import", "users.csv", "-w2", "--tag", "staff"}
	if err := app.Run(context.Background(), args); err != nil {
		panic(err)
	}
	fmt.Print(out.String())
	// Output:
	// users.csv with 2 workers, tags [staff]
}

// Example_middleware records the canonical command even when called by alias.
func Example_middleware() {
	app := command.New("shop")
	c := &Import{}
	app.Add(c)
	app.Use(func(next command.Handler) command.Handler {
		return func(ctx context.Context, cmd *command.Command) error {
			fmt.Println(cmd.Path(), "explicit workers", cmd.Provided(&c.Workers))
			return next(ctx, cmd)
		}
	})

	args := []string{"import", "users.csv", "--workers=4"}
	if err := app.Run(context.Background(), args); err != nil {
		panic(err)
	}
	// Output:
	// shop users:import explicit workers true
	// users.csv with 4 workers, tags []
}

// Example_bindings shows the parsed fields before an import service uses them.
func Example_bindings() {
	c := &Import{}
	app := command.New("shop")
	app.Add(c)
	app.Streams(nil, io.Discard, io.Discard)
	args := []string{
		"import", "users.csv", "-b250", "--timeout", "2m", "--format", "json",
		"-t", "staff,team", "--tag", "admin", "--dry-run=false",
	}
	if err := app.Run(context.Background(), args); err != nil {
		panic(err)
	}
	fmt.Println(c.File, c.BatchSize, c.Timeout, c.Format)
	fmt.Println(c.Tags, c.DryRun)
	// Output:
	// users.csv 250 2m0s json
	// [staff team admin] false
}

// Example_inputName derives the spelling used by CLI tooling.
func Example_inputName() {
	fmt.Println(command.InputName("BatchSize"))
	// Output:
	// batch-size
}
