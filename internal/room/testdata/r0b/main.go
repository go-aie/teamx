//go:build darwin

// Test-only proxy. Its only destination is the private channel next to it.
package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

func main() {
	if len(os.Args) != 4 || os.Args[1] != "send" || os.Args[2] != "--text" || strings.TrimSpace(os.Args[3]) == "" || !utf8.ValidString(os.Args[3]) {
		fmt.Fprintln(os.Stderr, "未发送，请使用 send --text '正文'")
		os.Exit(2)
	}
	path, err := os.Executable()
	if err != nil {
		os.Exit(2)
	}
	ok, result := send(filepath.Dir(path), os.Args[3])
	if !ok {
		fmt.Fprintln(os.Stderr, result)
		os.Exit(1)
	}
	fmt.Println(result)
}

func send(dir, text string) (bool, string) {
	const unavailable = "未发送，工作通道不可用"
	const unknown = "发送结果未知，请核对原操作，勿重发"
	id := rand.Text()
	body, err := json.Marshal([]string{id, text})
	if err != nil || len(body) > 16<<10 {
		return false, "未发送，正文超过原型上限"
	}
	open := func(name string, flags int) (*os.File, error) {
		return os.OpenFile(filepath.Join(dir, name), flags|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	}
	f, err := open("call", os.O_RDWR)
	if err != nil {
		return false, unavailable
	}
	defer f.Close()
	if unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}) != nil {
		return false, "未发送，通道正忙"
	}
	in, err := open("reply", os.O_RDONLY)
	if err != nil {
		return false, unavailable
	}
	defer in.Close()
	out, err := open("notify", os.O_WRONLY)
	if err != nil {
		return false, unavailable
	}
	defer out.Close()
	if f.Truncate(0) != nil {
		return false, unavailable
	}
	if _, err := f.Write(body); err != nil {
		return false, unavailable
	}
	if _, err := out.Write([]byte{1}); err != nil {
		return false, unavailable
	}
	if n, err := unix.Poll([]unix.PollFd{{Fd: int32(in.Fd()), Events: unix.POLLIN}}, 5000); err != nil || n != 1 {
		return false, unknown
	}
	var reply struct {
		ID, Result string
		OK         bool
	}
	if json.NewDecoder(in).Decode(&reply) != nil || reply.ID != id {
		return false, unknown
	}
	return reply.OK, reply.Result
}
