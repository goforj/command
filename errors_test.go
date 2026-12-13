package command

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// TestPrintError checks that the host decides when and where to print errors.
func TestPrintError(t *testing.T) {
	a := New("tool")
	var out bytes.Buffer
	a.Streams(nil, io.Discard, &out)
	a.Add(&fieldReceiver{setup: func(*Command) {}})
	err := a.Run(t.Context(), []string{"test", "--wrong"})
	if err == nil || out.Len() != 0 {
		t.Fatalf("unexpected diagnostic %v %s", err, &out)
	}
	if e := a.PrintError(err); e != nil || !strings.Contains(out.String(), "tool test --help") {
		t.Fatal(e, &out)
	}
	out.Reset()
	if e := a.PrintError(errors.New("failed")); e != nil || out.String() != "failed\n" {
		t.Fatal(e, &out)
	}
	a.ErrorRenderer(ErrorFunc(func(w io.Writer, err error) error { _, e := fmt.Fprint(w, "custom ", err); return e }))
	out.Reset()
	if e := a.PrintError(err); e != nil || out.String() != "custom "+err.Error() {
		t.Fatal(e, &out)
	}
}
