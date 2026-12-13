package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestCompletionScript checks the supported protocols and rejects executable injection.
func TestCompletionScript(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		script, err := CompletionScript(shell, "my-tool_2.exe")
		if err != nil || !strings.Contains(script, "my-tool_2.exe") || !strings.Contains(script, "__complete") {
			t.Fatalf("%s: %q, %v", shell, script, err)
		}
	}
	for _, name := range []string{"", "-tool", ".tool", "tool;id", "tool\nwhoami", "a/b", "$(id)", "é", "tool'"} {
		if script, err := CompletionScript("bash", name); err == nil || script != "" {
			t.Errorf("accepted unsafe executable %q", name)
		}
	}
	if _, err := CompletionScript("unknown", "tool"); err == nil {
		t.Fatal("accepted unknown shell")
	}
}

// TestComplete exercises command traversal, flag values, literal arguments, and private inputs.
func TestComplete(t *testing.T) {
	h := Help{Name: "tool", Path: "tool", Commands: []Help{
		{Name: "deploy", Path: "tool deploy", Aliases: []string{"d"}, Commands: []Help{{Name: "status", Path: "tool deploy status"}}, Flags: []Input{{Name: "region", Choices: []string{"east", "west"}}}, Args: []Input{{Name: "target", Choices: []string{"app", "api"}}, {Name: "files", Variadic: true, Choices: []string{"one", "two"}}}},
		{Name: "private", Hidden: true},
	}, Flags: []Input{
		{Name: "format", Aliases: []string{"output"}, Short: 'f', Choices: []string{"json", "text"}},
		{Name: "verbose", Short: 'v', Bool: true},
		{Name: "hidden", Hidden: true, Choices: []string{"secret"}},
		{Name: "token", Sensitive: true, Choices: []string{"secret"}},
	}, Args: []Input{{Name: "file", Choices: []string{"deploy", "alpha", "--literal"}}}}
	cases := []struct {
		name        string
		words, want []string
	}{
		{"empty", nil, []string{"--literal", "alpha", "d", "deploy"}},
		{"command prefix", []string{"de"}, []string{"deploy"}},
		{"nested", []string{"d", "st"}, []string{"status"}},
		{"leaf", []string{"deploy", "status", ""}, nil},
		{"flags", []string{"-"}, []string{"--format", "--output", "--token", "--verbose", "-f", "-v"}},
		{"inherited flags", []string{"d", "--r"}, []string{"--region"}},
		{"long value", []string{"--format", "j"}, []string{"json"}},
		{"alias value", []string{"--output", ""}, []string{"json", "text"}},
		{"cluster value", []string{"-vf", "j"}, []string{"json"}},
		{"cluster attached", []string{"-vfjson", "d", "a"}, []string{"api", "app"}},
		{"cluster bool", []string{"-vv", "d", "a"}, []string{"api", "app"}},
		{"short value", []string{"-f", "t"}, []string{"text"}},
		{"inline value", []string{"--format=t"}, []string{"--format=text"}},
		{"unknown inline", []string{"--unknown=a"}, nil},
		{"bool inline", []string{"--verbose=t"}, nil},
		{"consumed value", []string{"--format", "json", "d", "a"}, []string{"api", "app"}},
		{"inline consumed", []string{"--format=json", "d", "a"}, []string{"api", "app"}},
		{"bool consumed", []string{"-v", "d", "a"}, []string{"api", "app"}},
		{"unknown flag", []string{"--unknown", "d", "a"}, []string{"api", "app"}},
		{"literal flag", []string{"--", "--l"}, []string{"--literal"}},
		{"literal command", []string{"--", "deploy", ""}, nil},
		{"positional", []string{"alpha", ""}, nil},
		{"second positional", []string{"d", "app", "o"}, []string{"one"}},
		{"variadic", []string{"d", "app", "one", "t"}, []string{"two"}},
		{"hidden value", []string{"--hidden", ""}, nil},
		{"sensitive value", []string{"--token", ""}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := complete(h, tc.words, nil); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestCompleteDynamic ensures callbacks receive canonical paths and safe values survive filtering.
func TestCompleteDynamic(t *testing.T) {
	h := Help{Path: "tool run", Flags: []Input{{Name: "item", Choices: []string{"static"}}}}
	dynamic := func(path, name string, positional bool) []string {
		if positional || path != "tool run" || name != "item" {
			t.Fatalf("callback: %q %q", path, name)
		}
		return []string{"static", "dynamic", "", "bad\nline", "bad\ttab", "bad\rreturn", "with space", "\x1bescape"}
	}
	want := []string{"dynamic", "static", "with space"}
	if got := complete(h, []string{"--item", ""}, dynamic); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	h.Flags[0].Sensitive = true
	if got := complete(h, []string{"--item", ""}, func(string, string, bool) []string { t.Fatal("sensitive callback called"); return nil }); len(got) != 0 {
		t.Fatal(got)
	}
	h = Help{Args: []Input{{Name: "private", Hidden: true, Choices: []string{"secret"}}}}
	if got := complete(h, nil, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

// TestCompletionFlagPrecedence protects child overrides when inherited flags share a name.
func TestCompletionFlagPrecedence(t *testing.T) {
	flags := []Input{{Name: "format", Choices: []string{"parent"}}, {Name: "format", Choices: []string{"child"}}}
	if got := completionFlag(flags, "--format"); got != &flags[1] {
		t.Fatal("parent flag won")
	}
	if got := completionFlag(flags, "--missing"); got != nil {
		t.Fatal(got)
	}
}

// TestBashCompletionScript executes the script against a fake line-protocol command.
func TestBashCompletionScript(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash unavailable")
	}
	dir := t.TempDir()
	executable := filepath.Join(dir, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n[ \"$1\" = __complete ] || exit 1\nprintf '%s\\n' 'with space' 'two'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script, err := CompletionScript("bash", "tool")
	if err != nil {
		t.Fatal(err)
	}
	script += "COMP_WORDS=(tool '')\nCOMP_CWORD=1\n_command_746f6f6c\nprintf '<%s>\\n' \"${COMPREPLY[@]}\"\n"
	cmd := exec.Command(bash, "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if string(output) != "<with space>\n<two>\n" {
		t.Fatalf("%q", output)
	}
}

// TestCompletionPassthrough ends parent flag suggestions at the same boundary as dispatch.
func TestCompletionPassthrough(t *testing.T) {
	h := Help{Flags: []Input{{Name: "root"}}, Args: []Input{{Name: "args", Variadic: true, Passthrough: true}}}
	for _, words := range [][]string{{"child", "--r"}, {"--foreign", "--r"}, {"--", "--r"}, {"--root", "dir", "child", "--r"}} {
		if got := complete(h, words, nil); len(got) != 0 {
			t.Errorf("forwarded %v returned %v", words, got)
		}
	}
	if got := complete(h, []string{"--root", "dir", "--r"}, nil); !reflect.DeepEqual(got, []string{"--root"}) {
		t.Fatal(got)
	}
}
