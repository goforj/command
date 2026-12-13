// Command export previews a report request before any data is written.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"goforj.dev/command"
)

// Export selects a destination and controls how much data to send.
type Export struct {
	File    string
	URL     string
	Token   string
	Limit   int
	Verbose int
	Header  bool
	Columns []string
}

// Define checks the destination before Run can send any data.
func (c *Export) Define(cmd *command.Command) {
	cmd.Name("export").Summary("Preview a report export")
	cmd.Flag(&c.File).Path()
	cmd.Flag(&c.URL)
	cmd.Flag(&c.Token).Sensitive()

	cmd.OneOf(&c.File, &c.URL)
	cmd.Requires(&c.URL, &c.Token)
	cmd.Conflicts(&c.File, &c.Token)

	cmd.Flag(&c.Limit).Default(100).Parse(parseLimit).Validate(positive)
	cmd.Flag(&c.Verbose).Short('v').Counter()
	cmd.Flag(&c.Header).Default(true).Negatable()
	cmd.Flag(&c.Columns).Separator(':').Complete(columns)
}

// parseLimit accepts the same digit separators as the printed report.
func parseLimit(text string) (int, error) {
	return strconv.Atoi(strings.ReplaceAll(text, "_", ""))
}

// positive rejects an empty report.
func positive(limit int) error {
	if limit < 1 {
		return errors.New("limit must be positive")
	}
	return nil
}

// columns suggests fields available in the report.
func columns(context.Context) []string {
	return []string{"name", "email", "created"}
}

// Run prints the preview without exposing the token.
func (c *Export) Run(cmd *command.Command) error {
	_, err := fmt.Fprintf(cmd.Stdout(), "Rows %d, columns %v, header %t, verbosity %d\n",
		c.Limit, c.Columns, c.Header, c.Verbose)
	return err
}

// main leaves error reporting to the executable.
func main() {
	app := command.New("shop")
	app.Add(&Export{})
	if err := app.Run(context.Background(), os.Args[1:]); err != nil {
		_ = app.PrintError(err)
		os.Exit(1)
	}
}
