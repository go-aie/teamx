package room

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// A separate loopback listener keeps device authentication out of browser
// middleware. W3a has no Room, platform or dispatch capabilities.
func runWorkerServer(args []string, in io.Reader, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("worker-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state", "", "private grant directory")
	cert := flags.String("cert", "", "server certificate PEM")
	key := flags.String("key", "", "server private key PEM")
	port := flags.Int("port", 0, "loopback HTTPS port")
	var scope workerlink.Scope
	flags.StringVar(&scope.Account, "account", "", "approved account")
	flags.StringVar(&scope.Space, "space", "", "approved Space")
	flags.StringVar(&scope.Repository, "repo", "", "approved repository (inspection only)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *key == "" || *cert == "" || !scope.Valid() {
		return errors.New("require -state -account -space -repo -cert -key")
	}
	pair, err := tls.LoadX509KeyPair(*cert, *key)
	if err != nil {
		return err
	}
	if err = workerlink.PrivateDirectory(*dir); err != nil {
		return err
	}
	lock, err := lockDirectory(*dir)
	if err != nil {
		return err
	}
	defer unlockDirectory(lock)
	proxy, err := server.Open(filepath.Join(*dir, "grant.json"), scope)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	srv := http.Server{Handler: proxy, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}()
	done := make(chan error, 1)
	go func() { done <- srv.ServeTLS(l, "", "") }()
	fmt.Fprintf(out, "https://%s inspect only account=%q space=%q repo=%q (allow FINGERPRINT | status | inspect | revoke | quit)\n", l.Addr(), scope.Account, scope.Space, scope.Repository)
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		select {
		case err := <-done:
			return err
		default:
		}
		cmd := strings.TrimSpace(scanner.Text())
		switch {
		case cmd == "quit":
			return nil
		case cmd == "status":
			err = nil
		case cmd == "inspect":
			_, err = proxy.Inspect()
		case cmd == "revoke":
			err = proxy.Revoke()
		case strings.HasPrefix(cmd, "allow "):
			err = proxy.Allow(strings.TrimPrefix(cmd, "allow "))
		default:
			err = errors.New("expected allow FINGERPRINT, status, inspect, revoke or quit")
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			continue
		}
		if err = json.NewEncoder(out).Encode(proxy.Status()); err != nil {
			return err
		}
	}
	return scanner.Err()
}
