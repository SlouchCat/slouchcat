package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
)

// multicast runs the multicast companion of live TV (concept 31 section 8.2): in the host's
// network, on a Unix socket only, joining groups for the server and handing it the sockets. It
// reads no configuration of the server; deploy/compose.multicast.yaml starts it.
//
//	slouchcat multicast
//
// Environment: SLOUCHCAT_MULTICAST_SOCKET (default /run/slouchcat-multicast/multicast.sock) and
// SLOUCHCAT_MULTICAST_INTERFACES (comma-separated; empty = the interface with the default route).
func multicast(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return runMulticast(ctx, args, os.Getenv)
}

func runMulticast(ctx context.Context, args []string, getenv func(string) string) int {
	fs := flag.NewFlagSet("multicast", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "multicast: no arguments expected")
		return 2
	}
	path := getenv("SLOUCHCAT_MULTICAST_SOCKET")
	if path == "" {
		path = companion.DefaultSocket
	}
	var ifaces []string
	if v := getenv("SLOUCHCAT_MULTICAST_INTERFACES"); v != "" {
		ifaces = strings.Split(v, ",")
	}
	c, err := companion.New(companion.Config{Interfaces: ifaces})
	if err != nil {
		fmt.Fprintln(os.Stderr, "multicast:", err)
		return 2
	}
	ln, err := companion.Listen(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "multicast:", err)
		return 1
	}
	if err := c.Serve(ctx, ln); err != nil {
		fmt.Fprintln(os.Stderr, "multicast:", err)
		return 1
	}
	return 0
}
