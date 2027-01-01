//go:build !darwin && !linux

package room

import (
	"errors"
	"io"
)

func installedAccessConfig(string, int) (string, error) {
	return "", errors.New("service deployment requires Linux or macOS")
}

func (app Application) runService(_ []string, _, _ io.Writer) error {
	return errors.New("service deployment requires Linux or macOS")
}
