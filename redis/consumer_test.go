package redis_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/redis"
)

type inventory struct{}

func (inventory) Name() string { return "inventory" }

func (inventory) Register(r *stepport.Registry) error {
	r.Before(func(ctx context.Context) (context.Context, error) {
		sc, _ := stepport.FromContext(ctx)
		return ctx, sc.Set("sku", "pen-42")
	})
	return nil
}

func TestInventoryRecords(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEPPORT_FIXTURES", dir)
	for name, content := range map[string]string{
		"stepport.yaml": "fixtures: .\n",
		"label.txt":     "Blue pen (${sku})",
		"stock.json":    `{"sku":"${sku}","quantity":"#{number}"}`,
		"inventory.feature": `Feature: Inventory
  Scenario: Look up a product
    Then the Redis record "label" for "sku" should match "label.txt"
    And the Redis record "stock" for "sku" should match "stock.json"
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer func() { _ = listener.Close() }()
		err := serveRead(listener, "labels:pen-42", "Blue pen (pen-42)")
		if err == nil {
			err = serveRead(listener, "stock:PEN-42", `{"quantity":7,"sku":"pen-42"}`)
		}
		done <- err
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	suite := stepport.New(
		stepport.WithConfig(filepath.Join(dir, "stepport.yaml")),
		stepport.WithPaths(filepath.Join(dir, "inventory.feature")),
	)
	suite.Use(inventory{}, redis.NewRecords(
		redis.Reader{Addr: listener.Addr().String(), Username: "inventory_reader", Password: "test-only", MaxBytes: 128},
		redis.Record{Name: "label", Prefix: "labels:", Bindings: []string{"sku"}, Format: redis.Text},
		redis.Record{Name: "stock", Prefix: "stock:", Bindings: []string{"sku"}, Format: redis.JSON,
			Key: func(sku string) string { return "stock:" + strings.ToUpper(sku) }},
	))
	suite.Run(t)
}

// Compare the exact RESP requests without logging the arguments.
func serveRead(listener net.Listener, key, value string) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"AUTH", "inventory_reader", "test-only"},
		{"MULTI"}, {"GETRANGE", key, "0", "128"}, {"PEXPIRETIME", key}, {"TIME"}, {"EXEC"},
	} {
		var want strings.Builder
		fmt.Fprintf(&want, "*%d\r\n", len(args))
		for _, arg := range args {
			fmt.Fprintf(&want, "$%d\r\n%s\r\n", len(arg), arg)
		}
		got := make([]byte, want.Len())
		if _, err := io.ReadFull(conn, got); err != nil || string(got) != want.String() {
			return fmt.Errorf("expected %s request", args[0])
		}
		if args[0] == "AUTH" {
			if _, err := io.WriteString(conn, "+OK\r\n"); err != nil {
				return err
			}
		}
	}
	const reply = "+OK\r\n+QUEUED\r\n+QUEUED\r\n+QUEUED\r\n" +
		"*3\r\n$%d\r\n%s\r\n:-1\r\n*2\r\n$3\r\n100\r\n$1\r\n0\r\n"
	if _, err := fmt.Fprintf(conn, reply, len(value), value); err != nil {
		return err
	}
	if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
		return errors.New("expected connection close after EXEC")
	}
	return nil
}
