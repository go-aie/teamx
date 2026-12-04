// A real controlled child process; private credentials and HOME come from TeamX.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) != 3 || os.Args[1] != "items" {
		os.Exit(2)
	}
	subject := os.Getenv("CONTROLLED_SUBJECT")
	credential, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "credential"))
	if err != nil || string(credential) != subject || subject == "" {
		os.Exit(5)
	}
	if os.Args[2] == "block" {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGTERM)
		if os.WriteFile(filepath.Join(os.Getenv("HOME"), "started"), []byte(fmt.Sprint(os.Getpid())), 0600) != nil {
			os.Exit(5)
		}

		for {
			select {
			case <-signals:
				os.WriteFile(filepath.Join(os.Getenv("HOME"), "cancelled"), []byte("cancelled"), 0600)
				signals = nil
			default:
			}
			if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "release")); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if os.Args[2] == "overflow" {
		os.Stdout.Write(bytes.Repeat([]byte("x"), 8192))
		return
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"items": []string{subject + "/process"}})
}
