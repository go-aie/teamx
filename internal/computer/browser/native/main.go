// Command native is the Chrome Native Messaging relay for the Chrome
// work tab. It has no listener, service discovery or reconnect.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/internal/computer/browser/registration"
)

const (
	maxFrame = 64 << 10
)

var invalidFrame = errors.New("invalid browser frame")

func main() {
	if len(os.Args) < 2 || os.Args[1] != registration.Origin(registration.StoreID) {
		os.Exit(1)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	dir := filepath.Dir(exe)
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		os.Exit(1)
	}
	if filepath.Base(exe) == registration.Probe {
		go reportPending(dir, os.Stdout)
		if registration.Hold(dir, os.Stdin) != nil {
			os.Exit(1)
		}
		return
	}
	conn, err := net.DialTimeout("unix", filepath.Join(dir, "service.sock"), 2*time.Second)
	if err != nil {
		os.Exit(1)
	}
	defer conn.Close()
	// Either side going away ends this process and the grant. Never wait
	// for the other reader (Chrome's stdin may remain blocked).
	done := make(chan error, 2)
	go func() { done <- fromChrome(os.Stdin, conn) }()
	go func() { done <- toChrome(conn, os.Stdout) }()
	if <-done != nil {
		os.Exit(1)
	}
}

// A listener exists only until the user connects the task port. Never
// connect to it or send request details on the extension presence channel.
func reportPending(dir string, out io.Writer) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	previous := false
	for {
		info, err := os.Lstat(filepath.Join(dir, "service.sock"))
		pending := err == nil && info.Mode()&os.ModeSocket != 0 && time.Since(info.ModTime()) < time.Minute
		if pending != previous {
			msg, _ := json.Marshal(map[string]bool{"pending": pending})
			if toChrome(bytes.NewReader(msg), out) != nil {
				return
			}
			previous = pending
		}
		<-ticker.C
	}
}

func fromChrome(in io.Reader, out io.Writer) error {
	for {
		var size uint32
		if err := binary.Read(in, binary.NativeEndian, &size); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if size == 0 || size > maxFrame {
			return invalidFrame
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(in, data); err != nil {
			return err
		}
		var line bytes.Buffer
		if err := json.Compact(&line, data); err != nil {
			return invalidFrame
		}
		line.WriteByte('\n')
		if _, err := line.WriteTo(out); err != nil {
			return err
		}
	}
}

func toChrome(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, maxFrame+1)
	for scanner.Scan() {
		data := scanner.Bytes()
		if !json.Valid(data) {
			return invalidFrame
		}
		if err := binary.Write(out, binary.NativeEndian, uint32(len(data))); err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
	}
	return scanner.Err()
}
