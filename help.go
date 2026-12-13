package command

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Help describes a command independently of its execution and rendering.
type Help struct {
	Name, Path, Summary, Description, Group string
	Aliases                                 []string
	Commands                                []Help
	Flags, Args                             []Input
	Examples                                []Example
	Hidden                                  bool
	Deprecated                              string
}

// Input describes a flag or positional argument for help rendering.
type Input struct {
	Name, Help, Placeholder, Default, Env, Deprecated                    string
	Aliases, Choices                                                     []string
	Short                                                                rune
	Required, Hidden, Sensitive, HasDefault, Variadic, Bool, Passthrough bool
}

// Example pairs an optional explanation with an executable command line.
type Example struct{ Description, Command string }

// HelpOptions controls the built-in renderer. Width defaults to 80 columns;
// optional metadata is included only when its corresponding Show field is true.
type HelpOptions struct {
	ShowDefaults, ShowEnv, ShowAliases, ShowExamples, Compact bool
	Width                                                     int
}

// HelpRenderer writes a command's help to the supplied destination.
type HelpRenderer interface{ Render(io.Writer, Help) error }

// HelpFunc adapts a function to a HelpRenderer.
type HelpFunc func(io.Writer, Help) error

// Render delegates to the wrapped function.
func (f HelpFunc) Render(w io.Writer, help Help) error { return f(w, help) }

// Render writes readable, consistently wrapped help without modifying its input.
// Sensitive inputs never expose their defaults, including explicit empty defaults.
func (o HelpOptions) Render(w io.Writer, help Help) error {
	width := o.Width
	if width <= 0 {
		width = 80
	}
	var out bytes.Buffer
	section := func(title string) {
		if out.Len() > 0 && !o.Compact {
			out.WriteByte('\n')
		}
		if title != "" {
			fmt.Fprintln(&out, title+":")
		}
	}
	prose := help.Description
	if prose == "" {
		prose = help.Summary
	}
	if prose != "" {
		writeWrapped(&out, prose, "", "", width)
	}
	if help.Deprecated != "" {
		writeWrapped(&out, "Deprecated: "+help.Deprecated, "", "", width)
	}

	path := help.Path
	if path == "" {
		path = help.Name
	}
	usage := path
	for _, flag := range help.Flags {
		if !flag.Hidden {
			usage += " [flags]"
			break
		}
	}
	for _, arg := range help.Args {
		if arg.Hidden {
			continue
		}
		name := arg.Placeholder
		if name == "" {
			name = arg.Name
		}
		if arg.Variadic {
			name += "..."
		}
		if arg.Required {
			name = "<" + name + ">"
		} else {
			name = "[" + name + "]"
		}
		if arg.Passthrough {
			usage += " --"
		}
		usage += " " + name
	}
	for _, cmd := range help.Commands {
		if !cmd.Hidden {
			usage += " <command>"
			break
		}
	}
	if usage != "" {
		section("Usage")
		writeWrapped(&out, usage, "  ", "  ", width)
	}
	if o.ShowAliases && len(help.Aliases) > 0 {
		section("Aliases")
		writeWrapped(&out, strings.Join(help.Aliases, ", "), "  ", "  ", width)
	}
	groups := []string{}
	grouped := map[string][]helpRow{}
	for _, cmd := range help.Commands {
		if cmd.Hidden {
			continue
		}
		if _, exists := grouped[cmd.Group]; !exists {
			groups = append(groups, cmd.Group)
		}
		label := cmd.Name
		if o.ShowAliases && len(cmd.Aliases) > 0 {
			label += " (" + strings.Join(cmd.Aliases, ", ") + ")"
		}
		description := cmd.Summary
		if cmd.Deprecated != "" {
			description = appendHelp(description, "deprecated: "+cmd.Deprecated)
		}
		grouped[cmd.Group] = append(grouped[cmd.Group], helpRow{label, description})
	}
	for _, group := range groups {
		title := group
		if title == "" {
			title = "Commands"
		}
		section(title)
		writeHelpRows(&out, grouped[group], width)
	}
	for _, inputs := range []struct {
		title  string
		values []Input
		flags  bool
	}{{"Arguments", help.Args, false}, {"Flags", help.Flags, true}} {
		var rows []helpRow
		for _, input := range inputs.values {
			if input.Hidden {
				continue
			}
			rows = append(rows, helpRow{inputLabel(input, inputs.flags, o.ShowAliases), o.inputDescription(input)})
		}
		if len(rows) > 0 {
			section(inputs.title)
			writeHelpRows(&out, rows, width)
		}
	}
	if o.ShowExamples && len(help.Examples) > 0 {
		section("Examples")
		for i, example := range help.Examples {
			if i > 0 && !o.Compact {
				out.WriteByte('\n')
			}
			if example.Description != "" {
				writeWrapped(&out, example.Description, "  ", "  ", width)
			}
			// Preserve command lines so wrapping cannot change a copyable shell command.
			for _, line := range strings.Split(example.Command, "\n") {
				fmt.Fprintln(&out, "  "+line)
			}
		}
	}
	n, err := w.Write(out.Bytes())
	if err == nil && n != out.Len() {
		return io.ErrShortWrite
	}
	return err
}

// helpRow keeps display labels separate from prose during column layout.
type helpRow struct{ label, description string }

// appendHelp joins metadata without adding punctuation to an empty description.
func appendHelp(description, metadata string) string {
	if description == "" {
		return metadata
	}
	return description + " (" + metadata + ")"
}

// inputDescription keeps potentially secret defaults out of rendered metadata.
func (o HelpOptions) inputDescription(input Input) string {
	description := input.Help
	var metadata []string
	if input.Required {
		metadata = append(metadata, "required")
	}
	if len(input.Choices) > 0 && !input.Sensitive {
		metadata = append(metadata, "choices: "+strings.Join(input.Choices, ", "))
	}
	if o.ShowDefaults && input.HasDefault && !input.Sensitive {
		value := input.Default
		if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\n\r\t") {
			value = fmt.Sprintf("%q", value)
		}
		metadata = append(metadata, "default: "+value)
	}
	if o.ShowEnv && input.Env != "" {
		metadata = append(metadata, "env: "+input.Env)
	}
	if input.Deprecated != "" {
		metadata = append(metadata, "deprecated: "+input.Deprecated)
	}
	if len(metadata) > 0 {
		description = appendHelp(description, strings.Join(metadata, ", "))
	}
	return description
}

// inputLabel uses placeholders only for inputs that consume values.
func inputLabel(input Input, flag, aliases bool) string {
	if !flag {
		label := input.Name
		if input.Placeholder != "" {
			label = input.Placeholder
		}
		if input.Variadic {
			label += "..."
		}
		return label
	}
	var names []string
	if input.Short != 0 {
		names = append(names, "-"+string(input.Short))
	}
	names = append(names, "--"+input.Name)
	if aliases {
		for _, alias := range input.Aliases {
			names = append(names, aliasSpelling(alias))
		}
	}
	label := strings.Join(names, ", ")
	if !input.Bool {
		placeholder := input.Placeholder
		if placeholder == "" {
			placeholder = "value"
		}
		label += " <" + placeholder + ">"
	}
	return label
}

// writeHelpRows switches to stacked prose when labels would crowd narrow output.
func writeHelpRows(out *bytes.Buffer, rows []helpRow, width int) {
	longest := 0
	for _, row := range rows {
		if n := utf8.RuneCountInString(row.label); n > longest {
			longest = n
		}
	}
	stacked := longest+4 > width/2
	for _, row := range rows {
		if row.description == "" {
			fmt.Fprintln(out, "  "+row.label)
			continue
		}
		if stacked {
			fmt.Fprintln(out, "  "+row.label)
			writeWrapped(out, row.description, "    ", "    ", width)
		} else {
			prefix := "  " + row.label + strings.Repeat(" ", longest-utf8.RuneCountInString(row.label)+2)
			writeWrapped(out, row.description, prefix, strings.Repeat(" ", longest+4), width)
		}
	}
}

// writeWrapped preserves paragraph boundaries and never splits a word or rune.
func writeWrapped(out *bytes.Buffer, value, first, continuation string, width int) {
	for i, paragraph := range strings.Split(value, "\n") {
		prefix := continuation
		if i == 0 {
			prefix = first
		}
		words := strings.Fields(paragraph)
		line := prefix
		count := utf8.RuneCountInString(prefix)
		for j, word := range words {
			size := utf8.RuneCountInString(word)
			if j > 0 {
				if count+1+size > width {
					fmt.Fprintln(out, line)
					line = continuation
					count = utf8.RuneCountInString(continuation)
				} else {
					line += " "
					count++
				}
			}
			line += word
			count += size
		}
		fmt.Fprintln(out, strings.TrimRight(line, " "))
	}
}
