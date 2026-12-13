package command

import (
	"errors"
	"fmt"
	"io"
)

// ErrorRenderer formats diagnostics independently of normal help output.
type ErrorRenderer interface{ RenderError(io.Writer, error) error }

// ErrorFunc adapts a function for use as an ErrorRenderer.
type ErrorFunc func(io.Writer, error) error

// RenderError delegates to the underlying function.
func (f ErrorFunc) RenderError(w io.Writer, err error) error { return f(w, err) }

// ErrorRenderer selects the presentation used by PrintError.
func (a *App) ErrorRenderer(renderer ErrorRenderer) { a.diagnostics = renderer }

// PrintError renders a returned error once. Run leaves reporting and exit policy to the caller.
func (a *App) PrintError(err error) error {
	if a.diagnostics != nil {
		return a.diagnostics.RenderError(a.errOut, err)
	}
	var usage *UsageError
	if errors.As(err, &usage) {
		_, writeErr := fmt.Fprintf(a.errOut, "%v\nRun %q for help.\n", err, usage.Path+" --help")
		return writeErr
	}
	_, writeErr := fmt.Fprintln(a.errOut, err)
	return writeErr
}
