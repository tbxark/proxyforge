// bundle-server serves the encrypted bundle that "proxygen bundle" writes. It reads the text from a file, and reloads the file
// whenever it changes, so a new bundle needs no restart. The tokens come with each request.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tbxark/proxyforge/internal/bundle"
	"github.com/tbxark/proxyforge/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWith(ctx, os.Args[1:], os.Stderr)
}

func runWith(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("bundle-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:8092", "listen address")
	configs := fs.String("configs", "", "encrypted text written by proxygen bundle pack; reloaded when it changes (default ~/.config/proxygen/bundle.txt)")
	reload := fs.Duration("reload", 2*time.Second, "how often to check the configs file")
	redirect := fs.String("redirect", "", "optional redirect URL for unknown or unauthorized requests (default: 404 Not Found)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *reload <= 0 {
		return errors.New("-reload must be greater than 0")
	}

	// The home directory is only needed for the default; under systemd there is no $HOME, and the unit passes -configs.
	if *configs == "" {
		home, err := store.Home()
		if err != nil {
			return err
		}
		*configs = store.BundleTextPath(home)
	}
	src, err := bundle.OpenSource(*configs)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}

	watchCtx, watchCancel := context.WithCancel(ctx)
	defer watchCancel()
	go src.Watch(watchCtx, *reload)

	srv := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           bundle.HandlerWithRedirect(src, *redirect),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Fprintf(stderr, "serving %s on http://%s\n", *configs, listener.Addr().String())
	if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
