// Package invalid verifies mismatched declarations fail at the call site.
package invalid

import "goforj.dev/command"

// bad deliberately passes incompatible default and choice types.
func bad(c *command.Command, workers *int, format *string) {
	c.Flag(workers).Default("four")
	c.Flag(format).In("csv", 42)
}
