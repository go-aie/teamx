package codex

import (
	"context"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Read the active manual web proxy settings afresh on each app-server launch.
// PAC and auto-discovery rules cannot be represented by static proxy variables.
func systemProxy(ctx context.Context, noProxy bool) []string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return webProxyEnv(string(out), noProxy)
}

func webProxyEnv(raw string, noProxy bool) []string {
	settings := map[string]string{}
	var exceptions []string
	inExceptions := false
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "}" {
			inExceptions = false
			continue
		}
		k, v, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		if k == "ExceptionsList" {
			inExceptions = true
			continue
		}
		if inExceptions {
			if _, err := strconv.Atoi(k); err == nil {
				exceptions = append(exceptions, v)
			}
			continue
		}
		settings[k] = v
	}
	if settings["ProxyAutoConfigEnable"] == "1" || settings["ProxyAutoDiscoveryEnable"] == "1" {
		return nil
	}
	var env []string
	for _, scheme := range []string{"HTTP", "HTTPS"} {
		host := settings[scheme+"Proxy"]
		port, err := strconv.ParseUint(settings[scheme+"Port"], 10, 16)
		if settings[scheme+"Enable"] != "1" || err != nil || port == 0 || host == "" || strings.ContainsAny(host, " /@?#\\\t") || strings.Contains(host, ":") && net.ParseIP(host) == nil {
			continue
		}
		// macOS HTTPSProxy denotes an HTTP CONNECT proxy for HTTPS destinations.
		env = append(env, strings.ToLower(scheme)+"_proxy=http://"+net.JoinHostPort(host, strconv.Itoa(int(port))))
	}
	if len(env) > 0 && !noProxy && len(exceptions) > 0 {
		env = append(env, "no_proxy="+strings.Join(exceptions, ","))
	}
	return env
}
