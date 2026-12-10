package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/tbxark/proxyforge/internal/server"
	"github.com/tbxark/proxyforge/internal/webui"
)

func serve(ctx context.Context, graphPath string, o *options) error {
	return serveWith(ctx, graphPath, o, os.Stdout)
}

func serveWith(ctx context.Context, graphPath string, o *options, stdout io.Writer) error {
	ui, _ := webui.Dist()
	configsPath := o.configs
	if configsPath != "" {
		var err error
		if configsPath, err = filepath.Abs(configsPath); err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", o.addr)
	if err != nil {
		return err
	}
	handler := server.New(server.Options{
		BaseContext:  ctx,
		StatePath:    graphPath,
		ConfigsPath:  configsPath,
		UI:           ui,
		AllowedHosts: []string{o.addr, listener.Addr().String()},
	})
	url := "http://" + listener.Addr().String() + "/"
	fmt.Fprintln(stdout, "Web UI:     ", url)
	fmt.Fprintln(stdout, "Graph file: ", graphPath, " (edit it by hand or in the UI; changes sync both ways)")
	if ui == nil {
		fmt.Fprintln(stdout, "Note: this binary has no web UI built in; run \"make install\", or use \"make dev\" for development.")
	}
	if o.open {
		openBrowser(url)
	}
	srv := server.Listen(handler)
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(listener); err != nil && !errors.Is(err, server.ErrClosed) {
		return err
	}
	return nil
}

func openBrowser(url string) {
	name := map[string]string{"darwin": "open", "windows": "explorer"}[runtime.GOOS]
	if name == "" {
		name = "xdg-open"
	}
	_ = exec.Command(name, url).Start()
}
