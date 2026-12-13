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

// Define approximates the native CLI's four inputs per command.
func (c *benchmarkCmd) Define(cmd *command.Command) {
	cmd.Name(c.name)
	cmd.Summary("Process a job")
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

// TestDispatchAllocations catches allocation regressions without relying on runner speed.
func TestDispatchAllocations(t *testing.T) {
	app := command.New("shop")
	app.Add(&benchmarkCmd{name: "run"})
	args := []string{"run", "-vw8", "--tag=a,b", "--output=json"}
	ctx := t.Context()
	allocs := testing.AllocsPerRun(100, func() {
		if err := app.Run(ctx, args); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("allocations per dispatch: %.0f", allocs)
	if allocs > 48 {
		t.Fatalf("dispatch used %.0f allocations, budget is 48", allocs)
	}
}

// BenchmarkComplete measures a single flag lookup after registration across different tree sizes.
func BenchmarkComplete(b *testing.B) {
	for _, size := range []int{1, 50, 500} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			a := command.New("shop")
			for n := range size {
				a.Add(&benchmarkCmd{name: fmt.Sprintf("job:%d", n)})
			}
			if err := a.Validate(); err != nil {
				b.Fatal(err)
			}
			words := []string{fmt.Sprintf("job:%d", size-1), "--output", "j"}
			ctx := b.Context()
			for b.Loop() {
				if got, err := a.Complete(ctx, words); err != nil || len(got) != 1 || got[0] != "json" {
					b.Fatalf("%v: %v", got, err)
				}
			}
		})
	}
}

// TestCompletionAllocations catches accidental copies of sibling commands on a single flag lookup.
func TestCompletionAllocations(t *testing.T) {
	a := command.New("shop")
	for n := range 100 {
		a.Add(&benchmarkCmd{name: fmt.Sprintf("job:%d", n)})
	}
	ctx := t.Context()
	words := []string{"job:99", "--output", "j"}
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := a.Complete(ctx, words); err != nil {
			t.Fatal(err)
		}
	}); allocs > 20 {
		t.Fatalf("flag completion used %.0f allocations, budget is 20", allocs)
	}
}
