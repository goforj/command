package command_test

import (
	"os/exec"
	"strings"
	"testing"

	"goforj.dev/command"
)

// TestShellScripts executes generated completion code against instrumented shell builtins.
func TestShellScripts(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			binary, err := exec.LookPath(shell)
			if err != nil {
				t.Skip("shell unavailable")
			}
			script, err := command.CompletionScript(shell, "shop")
			if err != nil {
				t.Fatal(err)
			}
			setup := "complete(){ fn=$2; }; "
			invoke := "COMP_WORDS=(shop import --fo); COMP_CWORD=2; \"$fn\"; printf '%s\\n' \"${COMPREPLY[@]}\""
			if shell == "zsh" {
				setup = "compdef(){ fn=$1; }; compadd(){ shift; printf '%s\\n' \"$@\"; }; "
				invoke = "words=(shop import --fo); CURRENT=3; \"$fn\""
			}
			setup += "command(){ test \"$*\" = 'shop __complete import --fo' && echo --format; }\n"
			cmd := exec.Command(binary, "-c", setup+script+"\n"+invoke)
			out, err := cmd.CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != "--format" {
				t.Fatalf("%v %q", err, out)
			}
		})
	}
}
