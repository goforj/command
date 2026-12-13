package command_test

import (
	"fmt"
	"strconv"
	"testing"

	"goforj.dev/command"
)

type benchmarkCmd struct {
	name    string
	Workers int
	Verbose bool
	Output  string
	Tags    []string
}

// Signature approximates the native CLI's four inputs per command.
func (c *benchmarkCmd) Signature(cmd *command.Command) {
	cmd.Define(c.name, "Process a job")
	cmd.Flag(&c.Workers).Default(4).Short('w')
	cmd.Flag(&c.Verbose).Short('v')
	cmd.Flag(&c.Output).Default("csv").In("csv", "json")
	cmd.Flag(&c.Tags).Name("tag")
}

// Run keeps the benchmark focused on parsing and dispatch.
func (*benchmarkCmd) Run() error { return nil }

// BenchmarkRegistration includes model construction for both small and large applications.
func BenchmarkRegistration(b *testing.B) {
	for _, size := range []int{1, 50, 500} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			for b.Loop() {
				a := command.New("shop")
				for n := range size {
					a.Add(&benchmarkCmd{name: fmt.Sprintf("job:%d", n)})
				}
				if err := a.Validate(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
