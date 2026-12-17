//go:build !darwin && (!linux || (!amd64 && !arm64))

package main

import (
	"os"

	"github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func lockDevice(string) (*os.File, error) { return nil, workerlink.ErrProtocol }
