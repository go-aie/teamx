//go:build !unix

package registration

import (
	"errors"
	"io"
)

func Hold(string, io.Reader) error { return errors.New("unsupported platform") }
func Connected(string) bool        { return false }
