package console

import (
	"context"
	"fmt"
	"io"
	"os"
)

// Writer is an outbound adapter writing messages to an io.Writer (stdout by default).
type Writer struct {
	w io.Writer
}

func NewWriter(w io.Writer) *Writer {
	if w == nil {
		w = os.Stdout
	}
	return &Writer{w: w}
}

func (w *Writer) Write(_ context.Context, message string) error {
	_, err := fmt.Fprintln(w.w, message)
	return err
}
