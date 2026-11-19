package proxy_test

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/proxy"
	"github.com/foomo/dockprox/pkg/supervisor"
)

func ExampleServer() {
	cfg := &config.Config{Listen: "127.0.0.1:0", LogLevel: "info"}
	_ = cfg.Validate()

	routes, pool, _ := supervisor.Build(cfg)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	srv, _ := proxy.NewServer(ctx, proxy.Options{
		Listen: "127.0.0.1:0", Router: routes,
		Logger: log.New(io.Discard),
	})

	_ = srv.Serve(ctx)

	fmt.Println("served")
	// Output: served
}
