// bundle-server serves the encrypted bundle that bundle-encrypt writes. It reads the text from a file, and reloads the file
// whenever it changes, so a new bundle needs no restart. The tokens come with each request, as they do for the worker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/tbxark/proxy/internal/bundle"
	"github.com/tbxark/proxy/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8092", "listen address")
	configs := flag.String("configs", "", "encrypted text written by bundle-encrypt; reloaded when it changes (default ~/.config/proxygen/bundle.txt)")
	reload := flag.Duration("reload", 2*time.Second, "how often to check the configs file")
	flag.Parse()

	// The home directory is only needed for the default; under systemd there is no $HOME, and the unit passes -configs.
	if *configs == "" {
		home, err := store.Home()
		if err != nil {
			return err
		}
		*configs = filepath.Join(home, "bundle.txt")
	}
	src, err := bundle.OpenSource(*configs)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go src.Watch(ctx, *reload)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           bundle.Handler(src),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Fprintf(os.Stderr, "serving %s on http://%s\n", *configs, *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
