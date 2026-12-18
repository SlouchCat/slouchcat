package main

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
)

// TestMulticastCommand starts the companion on a socket in a temporary folder with the loopback
// interface allowed, asks it for its interfaces, has it refuse a unicast join (no test joins a
// real group, plan B.9) and stops it with its context.
func TestMulticastCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multicast.sock")
	env := map[string]string{"SLOUCHCAT_MULTICAST_SOCKET": path, "SLOUCHCAT_MULTICAST_INTERFACES": "lo"}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- runMulticast(ctx, nil, func(k string) string { return env[k] }) }()
	client := companion.NewClient(path)
	var ifaces []companion.Interface
	var err error
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ifaces, err = client.Interfaces(context.Background()); !errors.Is(err, companion.ErrMissing) {
			break
		}
	}
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" || !ifaces[0].Default {
		t.Fatalf("Interfaces = %+v, %v", ifaces, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, %v", fi, err)
	}
	_, err = client.Join(context.Background(), companion.Join{Group: netip.MustParseAddr("10.0.0.5"), Port: 5000})
	var re *companion.RefusedError
	if !errors.As(err, &re) || re.Code != companion.CodeNotMulticast {
		t.Fatalf("unicast join: %v", err)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("exit code %d", code)
	}
}

func TestMulticastCommandRefusesBadConfig(t *testing.T) {
	ctx := context.Background()
	if code := runMulticast(ctx, []string{"extra"}, func(string) string { return "" }); code != 2 {
		t.Errorf("argument: exit %d", code)
	}
	env := map[string]string{"SLOUCHCAT_MULTICAST_SOCKET": filepath.Join(t.TempDir(), "m.sock"), "SLOUCHCAT_MULTICAST_INTERFACES": "no-such-if0"}
	if code := runMulticast(ctx, nil, func(k string) string { return env[k] }); code != 2 {
		t.Errorf("unknown interface: exit %d", code)
	}
	env = map[string]string{"SLOUCHCAT_MULTICAST_SOCKET": filepath.Join(t.TempDir(), "no", "dir", "m.sock"), "SLOUCHCAT_MULTICAST_INTERFACES": "lo"}
	if code := runMulticast(ctx, nil, func(k string) string { return env[k] }); code != 1 {
		t.Errorf("missing folder: exit %d", code)
	}
}
