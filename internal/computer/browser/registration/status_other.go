//go:build !unix

package registration

import "errors"

func Hold(string, string, func() error) error { return errors.New("unsupported platform") }
func Held(string, string) bool                { return false }
