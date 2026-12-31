package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/jamezrin/router-admin-cli/drivers/mitrastar"
	"github.com/jamezrin/router-admin-cli/drivers/openwrt"
	"github.com/jamezrin/router-admin-cli/internal/cli"
	"github.com/jamezrin/router-admin-cli/router"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cli.New([]router.Driver{mitrastar.Driver{}, openwrt.Driver{}}).ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		stop()
		os.Exit(1)
	}
}
