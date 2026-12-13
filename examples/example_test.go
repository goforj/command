package examples_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrograms runs the same examples shown in the README.
func TestPrograms(t *testing.T) {
	files, err := filepath.Glob("*/main.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no examples", err)
	}
	for _, file := range files {
		name := filepath.Dir(file)
		t.Run(name, func(t *testing.T) {
			args, err := os.ReadFile(filepath.Join(name, "args.txt"))
			if err != nil {
				t.Fatal(err)
			}
			expected, err := os.ReadFile(filepath.Join(name, "output.txt"))
			if err != nil {
				t.Fatal(err)
			}
			flags := []string{"run"}
			if raceEnabled {
				flags = append(flags, "-race")
			}
			flags = append(flags, "./"+name)
			cmd := exec.Command("go", append(flags, strings.Fields(string(args))...)...)
			got, err := cmd.CombinedOutput()
			if err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != string(expected) {
				t.Fatalf("%v\n%s\nwant %s", err, got, expected)
			}
		})
	}
}
