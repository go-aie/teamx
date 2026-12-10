package command

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// Launch contains service-selected programs and policy, never request options.
type Launch struct {
	RecoveryRoot                            string // Space-private root; enabled only for durable preparation
	ReceiptKey                              string // single-use inner receipt authentication, consumed from a pipe before workload start
	Helper, Node, Runtime, Supervisor, Temp string
	Policy                                  json.RawMessage
	Executable                              string
	Args, Environment                       []string
	Directory                               string
}

func controlFile(data []byte) (*os.File, error) {
	f, err := os.CreateTemp("", "teamx-command-control-")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		_, err = f.Seek(0, 0)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

type cancelWriter struct {
	io.Writer
	cancel context.CancelFunc
}

// Requests use a file descriptor for streaming input. Finite in-memory input
// is materialized before spawn, avoiding exec's potentially unconsumed copier.
func inputFile(input io.Reader) (*os.File, bool, error) {
	if input == nil {
		return nil, false, nil
	}
	if f, ok := input.(*os.File); ok {
		return f, false, nil
	}
	switch input.(type) {
	case *bytes.Reader, *bytes.Buffer, *strings.Reader:
		data, err := io.ReadAll(io.LimitReader(input, (1<<20)+1))
		if err != nil || len(data) > 1<<20 {
			return nil, false, io.ErrShortBuffer
		}
		f, err := controlFile(data)
		return f, true, err
	default:
		return nil, false, io.ErrNoProgress
	}
}

func (w cancelWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err != nil || n != len(p) {
		w.cancel()
	}
	return n, err
}
