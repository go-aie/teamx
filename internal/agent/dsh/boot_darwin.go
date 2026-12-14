package dsh

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"
)

// A service process cannot span host boots. Never persist the hardware UUID.
var currentBoot = sync.OnceValue(func() *localBoot {
	id, err := syscall.Sysctl("kern.bootsessionuuid")
	if err != nil || !validBootID(id) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return nil
	}
	match := regexp.MustCompile(`"IOPlatformUUID" = "([^"]+)"`).FindSubmatch(out)
	if len(match) != 2 || !validBootID(string(match[1])) {
		return nil
	}
	return &localBoot{Host: fmt.Sprintf("%x", sha256.Sum256(match[1])), ID: id}
})
