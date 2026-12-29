package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"

	"github.com/marein/dev-cockpit/internal/config"
)

// listenError words a refused address. A port only root may open is what the
// default address of a first start runs into.
func listenError(addr string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		host, _, _ := net.SplitHostPort(addr)
		return fmt.Errorf("failed to listen on %s: %w. Ports below 1024 usually need root, pick a higher one: --addr %s", addr, err, net.JoinHostPort(host, "3000"))
	}
	return fmt.Errorf("failed to listen on %s: %w", addr, err)
}

// loginNotes is what the start says about a login nobody has set yet.
func loginNotes(cfg config.Config) []string {
	var notes []string
	if cfg.UsesDefaultPassword() {
		notes = append(notes, fmt.Sprintf("log in as %q with the default password \"password\", change it with --auth-password-hash, dev-cockpit hash-password makes the hash", cfg.AuthUsername))
	}
	if cfg.UsesDefaultCookieKey() {
		notes = append(notes, "sessions are signed with the public default key, set a random one with --session-cookie-key")
	}
	return notes
}

// serveHTTP names the listener's own address, never the configured one, so
// a port of 0 shows the port the system picked.
func serveHTTP(server *http.Server, listener net.Listener, certFile, keyFile string) error {
	addr := listener.Addr().String()
	if certFile != "" {
		log.Printf("listening on https://%s", addr)
		return server.ServeTLS(listener, certFile, keyFile)
	}
	log.Printf("listening on http://%s", addr)
	return server.Serve(listener)
}
