package command

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// CompletionScript returns a shell script that requests newline-separated candidates from name.
func CompletionScript(shell, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("command: completion executable name is empty")
	}
	for i, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '_' || r == '-' || r == '.')) {
			return "", fmt.Errorf("command: unsafe completion executable name %q", name)
		}
	}
	functionName := fmt.Sprintf("_command_%x", name)
	switch shell {
	case "bash":
		return fmt.Sprintf(`%[2]s() {
    local candidate
    COMPREPLY=()
    while IFS= read -r candidate; do
        COMPREPLY+=("$candidate")
    done < <(command %[1]s __complete "${COMP_WORDS[@]:1:COMP_CWORD}")
}
complete -F %[2]s %[1]s
`, name, functionName), nil
	case "zsh":
		return fmt.Sprintf(`#compdef %[1]s
%[2]s() {
    local -a candidates
    candidates=("${(@f)$(command %[1]s __complete "${words[@]:1:$((CURRENT-1))}")}")
    compadd -- "${candidates[@]}"
}
compdef %[2]s %[1]s
`, name, functionName), nil
	case "fish":
		return fmt.Sprintf(`complete -c %s -f -a '(command %s __complete (commandline -opc)[2..-1] "(commandline -ct)")'
`, name, name), nil
	case "powershell":
		return fmt.Sprintf(`Register-ArgumentCompleter -Native -CommandName '%s' -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $arguments = @($commandAst.CommandElements | Select-Object -Skip 1 | Where-Object { $_.Extent.EndOffset -le ($cursorPosition - $wordToComplete.Length) } | ForEach-Object { $_.Value })
    & '%s' __complete @arguments $wordToComplete | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new("'" + $_.Replace("'", "''") + "'", $_, 'ParameterValue', $_)
    }
}
`, name, name), nil
	default:
		return "", fmt.Errorf("command: unsupported completion shell %q", shell)
	}
}

// completionLookup distinguishes flags from positional arguments with the same public name.
type completionLookup func(selected *node, name string, positional bool) []string

// Complete suggests static candidates from metadata without invoking application callbacks.
// The last word is the prefix being completed. Pass an empty last word after a space.
func (h Help) Complete(words []string) []string {
	return h.complete(words, nil, nil)
}

// complete uses the live index when available so a flag lookup never copies unrelated commands.
func (h Help) complete(words []string, live *node, dynamic completionLookup) []string {
	prefix := ""
	if len(words) > 0 {
		prefix, words = words[len(words)-1], words[:len(words)-1]
	}
	flags := slices.Clip(h.Flags)
	positional := 0
	literal := false
	var pending *Input
	for _, word := range words {
		if pending != nil {
			pending = nil
			continue
		}
		if !literal && word == "--" {
			literal = true
			continue
		}
		pass := positional < len(h.Args) && h.Args[positional].Passthrough
		if !literal && len(word) > 1 && strings.HasPrefix(word, "-") {
			input, inline := consumedFlag(flags, word)
			if input == nil && pass {
				return nil
			}
			if input != nil && !input.Bool && !inline {
				pending = input
			}
			continue
		}
		if !literal && positional == 0 {
			if live != nil {
				if child := live.children[word]; child != nil {
					live, h = child, child.cmd.meta
					flags = append(flags, h.Flags...)
					continue
				}
			} else if child, ok := h.child(word); ok {
				h = child
				flags = append(flags, h.Flags...)
				continue
			}
		}
		if pass {
			return nil
		}
		positional++
	}
	if pending != nil {
		return completionValues(live, *pending, prefix, false, dynamic)
	}
	if !literal && strings.HasPrefix(prefix, "-") {
		if name, value, inline := strings.Cut(prefix, "="); inline {
			if input := completionFlag(flags, name); input != nil && !input.Bool {
				values := completionValues(live, *input, value, false, dynamic)
				for i := range values {
					values[i] = name + "=" + values[i]
				}
				return values
			}
			return nil
		}
		var candidates []string
		for _, input := range flags {
			if input.Hidden {
				continue
			}
			candidates = append(candidates, "--"+input.Name)
			for _, alias := range input.Aliases {
				candidates = append(candidates, aliasSpelling(alias))
			}
			if input.Short != 0 {
				candidates = append(candidates, "-"+string(input.Short))
			}
		}
		return completionCandidates(candidates, prefix)
	}
	var candidates []string
	if !literal && positional == 0 {
		add := func(child Help) {
			if !child.Hidden {
				candidates = append(candidates, child.Name)
				candidates = append(candidates, child.Aliases...)
			}
		}
		if live != nil {
			for _, child := range live.ordered {
				add(child.cmd.meta)
			}
		} else {
			for _, child := range h.Commands {
				add(child)
			}
		}
	}
	for i, input := range h.Args {
		if positional == i || input.Variadic && positional >= i {
			candidates = append(candidates, completionValues(live, input, prefix, true, dynamic)...)
			break
		}
	}
	return completionCandidates(candidates, prefix)
}

// child resolves a name or alias in detached metadata, which has no parser index.
func (h Help) child(word string) (Help, bool) {
	for _, child := range h.Commands {
		if child.Name == word || slices.Contains(child.Aliases, word) {
			return child, true
		}
	}
	return Help{}, false
}

// consumedFlag follows short clusters until the first flag that takes a value.
func consumedFlag(flags []Input, word string) (*Input, bool) {
	name, _, inline := strings.Cut(word, "=")
	if strings.HasPrefix(word, "--") {
		return completionFlag(flags, name), inline
	}
	var input *Input
	for index, ch := range name[1:] {
		input = completionFlag(flags, "-"+string(ch))
		if input == nil || !input.Bool {
			return input, inline || len(name) > 1+index+len(string(ch))
		}
	}
	return input, inline
}

// completionFlag resolves long aliases and short names with child flags taking precedence.
func completionFlag(flags []Input, name string) *Input {
	for i := len(flags) - 1; i >= 0; i-- {
		input := &flags[i]
		if name == "--"+input.Name || input.Short != 0 && name == "-"+string(input.Short) {
			return input
		}
		for _, alias := range input.Aliases {
			if name == aliasSpelling(alias) {
				return input
			}
		}
	}
	return nil
}

// completionValues keeps private inputs out of both static and dynamic suggestions.
func completionValues(selected *node, input Input, prefix string, positional bool, dynamic completionLookup) []string {
	if input.Hidden || input.Sensitive {
		return nil
	}
	candidates := append([]string(nil), input.Choices...)
	if dynamic != nil {
		candidates = append(candidates, dynamic(selected, input.Name, positional)...)
	}
	return completionCandidates(candidates, prefix)
}

// completionCandidates filters protocol control characters and stabilizes candidate order.
func completionCandidates(candidates []string, prefix string) []string {
	var result []string
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		if candidate == "" || !strings.HasPrefix(candidate, prefix) || seen[candidate] || strings.ContainsFunc(candidate, unicode.IsControl) {
			continue
		}
		seen[candidate] = true
		result = append(result, candidate)
	}
	slices.Sort(result)
	return result
}
