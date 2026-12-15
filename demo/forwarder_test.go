//go:build integration

package demo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/ndn"
)

func privateForwarder(t *testing.T, ctx context.Context) string {
	dir := t.TempDir()
	socket := filepath.Join(dir, "fw.sock")
	// Some ndnd builds still try wildcard UDP on Linux. Port zero makes
	// those listener URIs invalid; suppress the expected diagnostics.
	config := fmt.Sprintf(`
core: {log_level: FATAL}
faces:
  udp: {enabled_unicast: false, port_unicast: 0, enabled_multicast: false}
  tcp: {enabled: false}
  unix: {enabled: true, socket_path: %q}
  websocket: {enabled: false}
  http3: {enabled: false}
fw: {threads: 1}
tables:
  content_store: {capacity: 0, admit: false, serve: false}
  rib: {readvertise_nlsr: false}
`, socket)
	check(t, os.WriteFile(filepath.Join(dir, "fw.yml"), []byte(config), 0600))
	cmd := exec.CommandContext(ctx, "ndnd", "fw", "run", "fw.yml")
	cmd.Dir, cmd.Env = dir, []string{"HOME=" + dir}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	check(t, cmd.Start())
	t.Cleanup(func() { cmd.Wait() }) // reap our child after deferred cancellation
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ndnd did not open its private socket")
		}
	}
	return socket
}

func TestForwarder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	socket := privateForwarder(t, ctx)
	producer := engine.NewBasicEngine(engine.NewUnixFace(socket))
	consumer := engine.NewBasicEngine(engine.NewUnixFace(socket))
	check(t, producer.Start())
	defer stopEngine(t, producer)
	check(t, consumer.Start())
	defer stopEngine(t, consumer)

	runDemo(t, func(name enc.Name, wire enc.Wire) (ndn.Data, enc.Wire) {
		check(t, producer.RegisterRoute(name))
		return roundTrip(t, ctx, producer, consumer, name, wire, 1)
	})
}
