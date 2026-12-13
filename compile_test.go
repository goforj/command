package command_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestTypeErrors protects the public generic method signatures.
func TestTypeErrors(t *testing.T) {
	out, err := exec.Command("go", "build", "./testdata/invalid").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "four") || !strings.Contains(string(out), "42") {
		t.Fatalf("expected both compiler errors: %v\n%s", err, out)
	}
}
