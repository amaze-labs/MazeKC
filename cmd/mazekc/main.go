// SPDX-License-Identifier: AGPL-3.0-or-later

// Command mazekc serves the MazeKC API and PWA.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
	"k8s.io/klog/v2"

	"github.com/amaze-labs/MazeKC/internal/api"
	"github.com/amaze-labs/MazeKC/internal/auth"
	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/config"
	"github.com/amaze-labs/MazeKC/internal/registry"
	"github.com/amaze-labs/MazeKC/internal/server"
	"github.com/amaze-labs/MazeKC/internal/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = "usage: mazekc [serve|hash|check|version] [-config path]"

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = runServe(args)
	case "hash":
		err = runHash()
	case "check":
		err = runCheck(args)
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "mazekc %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

// configPath resolves -config, then MAZEKC_CONFIG, then the default.
func configPath(cmd string, args []string) (string, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	path := fs.String("config", envOr("MAZEKC_CONFIG", "/etc/mazekc/config.yaml"), "path to the YAML config")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	return *path, nil
}

// runCheck validates the config and exits.
func runCheck(args []string) error {
	path, err := configPath("check", args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	fmt.Printf("config ok: %d cluster(s)\n", len(cfg.Clusters))
	return nil
}

// passwordHashFromEnv reads MAZEKC_PASSWORD_HASH and refuses anything but
// a bcrypt hash: a mangled one would start fine, then turn every login away
// as a wrong password until the limiter locked the owner out.
func passwordHashFromEnv() (string, error) {
	h := os.Getenv("MAZEKC_PASSWORD_HASH")
	if h == "" {
		return "", errors.New("MAZEKC_PASSWORD_HASH is not set; generate one with: mazekc hash")
	}
	if err := auth.CheckHash(h); err != nil {
		return "", errors.New("MAZEKC_PASSWORD_HASH is not a bcrypt hash — quote it in .env (single quotes, so its $ signs are not expanded); generate one with: mazekc hash")
	}
	return h, nil
}

func runServe(args []string) error {
	path, err := configPath("serve", args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	passwordHash, err := passwordHashFromEnv()
	if err != nil {
		return err
	}
	rawKey := os.Getenv("MAZEKC_SESSION_KEY")
	if rawKey == "" {
		return errors.New("MAZEKC_SESSION_KEY is not set; generate one with: openssl rand -base64 32")
	}
	key, err := base64.StdEncoding.DecodeString(rawKey)
	if err != nil {
		return fmt.Errorf("MAZEKC_SESSION_KEY must be base64: %w", err)
	}
	// Secure unless explicitly turned off (http://localhost development).
	secure := os.Getenv("MAZEKC_SECURE_COOKIE") != "false"
	sessions, err := auth.NewSessions(key, secure, passwordHash)
	if err != nil {
		return err
	}
	static, err := web.Handler()
	if err != nil {
		return err
	}
	log := slog.Default()
	routeKlog(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cluster.Version = version
	manager, err := cluster.NewManager(cfg, log)
	if err != nil {
		return err
	}
	manager.Start(ctx)

	images := registry.New(registryConfig(cfg.Images), "MazeKC/"+version, log)
	go images.Run(ctx, func() []registry.Want { return api.ImageWants(manager, images) },
		func() { manager.Bus().Publish(cluster.Change{Images: true}) })

	handler := server.New(server.Options{
		Auth:    auth.NewHandler(passwordHash, sessions),
		API:     api.New(manager, cfg.Secrets, images, log),
		Static:  static,
		Version: version,
		HSTS:    secure,
	})

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: the SSE stream and pod log streaming are long-lived responses.
	}
	// Streams run until the client goes away, so Shutdown cancels every
	// request context: otherwise an open PWA would hold shutdown until its
	// timeout.
	baseCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	srv.BaseContext = func(net.Listener) context.Context { return baseCtx }
	srv.RegisterOnShutdown(cancelRequests)

	names := make([]string, 0, len(cfg.Clusters))
	for _, c := range cfg.Clusters {
		names = append(names, c.Name)
	}
	log.Info("mazekc starting", "version", version, "listen", cfg.Listen, "clusters", names)

	return serve(srv, ctx, srv.ListenAndServe)
}

// registryConfig turns the images section into the registry service's settings.
func registryConfig(c config.ImagesConfig) registry.Config {
	out := registry.Config{Enabled: c.LookupsOn(), Refresh: c.Refresh}
	for _, m := range c.Mirrors {
		out.Mirrors = append(out.Mirrors, registry.Mirror{Host: m.Host, Upstream: m.Upstream, Prefix: m.Prefix})
	}
	return out
}

// serve runs listenAndServe (srv.ListenAndServe in production) until ctx is
// cancelled, then waits for srv's graceful shutdown to actually finish before
// returning.
//
// Shutdown closes the listener immediately, which is exactly what makes
// ListenAndServe return http.ErrServerClosed -- long before Shutdown's own
// poll loop has waited out active connections. Returning as soon as
// ListenAndServe does (the previous bug here) lets the process exit while a
// response is still being written -- fatal for the SSE and log streams this
// server deliberately leaves without a WriteTimeout.
func serve(srv *http.Server, ctx context.Context, listenAndServe func() error) error {
	shutdownErr := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		shutdownErr <- srv.Shutdown(shutdownCtx)
	}()

	if err := listenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		// The server never shut down cleanly (e.g. the port was already in
		// use), so ctx may never be cancelled and the goroutine above may
		// never fire. Waiting on shutdownErr here could block forever.
		return err
	}
	// listenAndServe only returns ErrServerClosed once Shutdown has been
	// called, so the goroutine above is guaranteed to send.
	return <-shutdownErr
}

// routeKlog sends client-go's klog output through slog. Anything below an
// error is client-go chatter (retries, throttling) and goes to debug.
func routeKlog(log *slog.Logger) {
	klog.SetSlogLogger(slog.New(demoteHandler{log.Handler()}))
}

// demoteHandler logs every record below slog.LevelError at debug level, and
// strips URL userinfo from the message and the attributes: client-go errors
// carry request URLs, and a kubeconfig server may hold user:password@.
type demoteHandler struct{ slog.Handler }

func (h demoteHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.Handler.Enabled(ctx, demote(l))
}

func (h demoteHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, demote(r.Level), cluster.StripUserinfo(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(cleanAttr(a))
		return true
	})
	return h.Handler.Handle(ctx, out)
}

func (h demoteHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = cleanAttr(a)
	}
	return demoteHandler{h.Handler.WithAttrs(clean)}
}

// cleanAttr strips URL userinfo from a's strings, groups included. Any other
// value that may hold text (an error, a *url.URL, a struct) is logged as its
// cleaned string; numbers, times and the like pass as they are.
func cleanAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, cluster.StripUserinfo(v.String()))
	case slog.KindAny:
		return slog.String(a.Key, cluster.StripUserinfo(fmt.Sprint(v.Any())))
	case slog.KindGroup:
		group := v.Group()
		clean := make([]slog.Attr, len(group))
		for i, g := range group {
			clean[i] = cleanAttr(g)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(clean...)}
	}
	return slog.Attr{Key: a.Key, Value: v}
}

func (h demoteHandler) WithGroup(name string) slog.Handler {
	return demoteHandler{h.Handler.WithGroup(name)}
}

func demote(l slog.Level) slog.Level {
	if l < slog.LevelError {
		return slog.LevelDebug
	}
	return l
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// runHash prints a bcrypt hash for a password read from the terminal or stdin,
// for use as MAZEKC_PASSWORD_HASH.
func runHash() error {
	password, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	fmt.Println(hash)
	return nil
}

// minPasswordLength: with one shared password and no second factor, the
// password is the whole defence, so refuse short ones when hashing.
const minPasswordLength = 12

func hashPassword(password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < minPasswordLength {
		return "", fmt.Errorf("password is too short (%d characters): use at least %d", n, minPasswordLength)
	}
	return auth.HashPassword(password)
}

func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	return readPasswordFromReader(os.Stdin)
}

// readPasswordFromReader reads a password from r, handling both newline-terminated
// and EOF-terminated input. It returns io.EOF as nil since EOF is a valid end-of-input
// marker when we've already read data.
func readPasswordFromReader(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	line = strings.TrimRight(line, "\r\n")
	if err == io.EOF {
		// EOF is OK as long as we have some data
		return line, nil
	}
	return line, err
}
