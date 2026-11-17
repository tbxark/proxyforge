package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/tbxark/proxy/internal/server"
	"github.com/tbxark/proxy/internal/webui"
)

func serve(ctx context.Context, graphPath string, o *options) error {
	ui, _ := webui.Dist()
	configsPath := o.configs
	if configsPath != "" {
		var err error
		if configsPath, err = filepath.Abs(configsPath); err != nil {
			return err
		}
	}
	handler := server.New(server.Options{StatePath: graphPath, ConfigsPath: configsPath, UI: ui, AllowedHosts: []string{o.addr}})
	listener, err := net.Listen("tcp", o.addr)
	if err != nil {
		return err
	}
	url := "http://" + listener.Addr().String() + "/"
	fmt.Println("Web UI:     ", url)
	fmt.Println("Graph file: ", graphPath, " (edit it by hand or in the UI; changes sync both ways)")
	if ui == nil {
		fmt.Println("Note: this binary has no web UI built in; run \"make install\", or use \"make dev\" for development.")
	}
	if o.open {
		openBrowser(url)
	}
	srv := server.Listen(handler)
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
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
