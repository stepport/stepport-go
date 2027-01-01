package inventory_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/logging"
)

type trial struct {
	ctx         context.Context
	url, prefix string
	private     []string
	reader      *awss3.Client
}

func startTrial(t *testing.T, mode string) *trial {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	run, writer := rand.Text(), rand.Text()
	id, secret := "stock-reader-"+rand.Text(), rand.Text()
	prefix := "runs/" + run + "/"
	const base, suffix = "/inventory-exports/", "snapshots/north.csv"
	key, foreign := base+prefix+suffix, base+"foreign/"+suffix
	type object struct{ body, kind, batch string }
	sentinel := object{"untouched", "text/plain", "foreign"}
	objects := map[string]object{foreign: sentinel}
	var puts, gets atomic.Int32
	release, stored := make(chan struct{}), make(chan struct{})
	expected := key
	if mode == "prefix" {
		prefix, expected = "foreign/", foreign
	}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.Method == http.MethodPut {
			if puts.Add(1) != 1 || r.URL.Path != key || auth != "Bearer "+writer || r.Header.Get("If-None-Match") != "*" {
				t.Error("unexpected inventory write")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			data, err := io.ReadAll(io.LimitReader(r.Body, 1025))
			if err != nil || len(data) > 1024 {
				t.Error("invalid inventory body")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Hold the actual write until the reader has observed a missing
			// key. No sleeps or stale reads after a successful PUT.
			if mode == "ok" {
				select {
				case <-release:
				case <-r.Context().Done():
					t.Error("inventory export was never released")
					return
				}
			}
			objects[key] = object{string(data), r.Header.Get("Content-Type"), r.Header.Get("X-Amz-Meta-Batch")}
			close(stored)
			w.WriteHeader(http.StatusOK)
			return
		}
		// Check reader identity and path on the SDK request. This local
		// protocol double does not verify the cryptographic signature.
		count := gets.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != expected ||
			!strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential="+id+"/") || !strings.Contains(auth, "Signature=") {
			t.Error("unexpected inventory read")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Path != key || mode == "denied" {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "<Error><Code>AccessDenied</Code><Message>private-inventory</Message></Error>")
			return
		}
		if mode == "cancel" {
			cancel()
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
				t.Error("inventory read ignored cancellation")
			}
			return
		}
		if mode == "ok" && count == 1 {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
			close(release)
			return
		}
		select {
		case <-stored:
		case <-r.Context().Done():
			t.Error("inventory export did not arrive")
			return
		}
		item := objects[key]
		switch mode {
		case "corrupt":
			item.body = strings.Replace(item.body, "B29,7", "B29,8", 1)
		case "metadata":
			item.batch = "private-inventory"
		}
		w.Header().Set("Content-Type", item.kind)
		w.Header().Set("X-Amz-Meta-Batch", item.batch)
		io.WriteString(w, item.body)
	}))
	t.Cleanup(func() {
		store.Close()
		want := int32(1)
		if mode == "ok" {
			want = 2
		}
		if puts.Load() != 1 || gets.Load() != want || len(objects) != 2 {
			t.Error("unexpected inventory object or call count")
		}
		delete(objects, key)
		if len(objects) != 1 || objects[foreign] != sentinel {
			t.Error("inventory cleanup changed a foreign object")
		}
	})
	h := &http.Client{
		Timeout:       time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(h.CloseIdleConnections)
	reader := awss3.New(awss3.Options{
		BaseEndpoint: aws.String(store.URL), Region: "us-east-1", UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: id, SecretAccessKey: secret}, nil
		}),
		HTTPClient: h, Retryer: aws.NopRetryer{}, Logger: logging.Nop{},
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	port := store.Listener.Addr().(*net.TCPAddr).Port
	url := startApp(t, port, run, writer, mode == "ok")
	t.Setenv("INVENTORY_URL", url)
	return &trial{ctx: ctx, url: url, prefix: prefix, reader: reader, private: []string{writer, id, secret, run}}
}

func startApp(t *testing.T, port int, run, writer string, lookup bool) string {
	t.Helper()
	path := os.Getenv("INVENTORY_APP")
	if !filepath.IsAbs(path) {
		t.Fatal("build the inventory app and set INVENTORY_APP to its absolute path")
	}
	// Canceling a scenario must not kill the service before its writer drains.
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(stop)
	cmd := exec.CommandContext(ctx, path)
	cmd.Env = []string{fmt.Sprintf("STORE_PORT=%d", port), "RUN_ID=" + run, "WRITER_TOKEN=" + writer}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal("inventory input pipe unavailable")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		t.Fatal("inventory service start failed")
	}
	log := bufio.NewReader(stdout)
	t.Cleanup(func() {
		stdin.Close()
		requests, err := io.ReadAll(io.LimitReader(log, 128))
		want := "POST\n"
		if lookup {
			want += "GET\n"
		}
		if cmd.Wait() != nil || err != nil || string(requests) != want {
			t.Error("inventory service failed or received unexpected requests")
		}
	})
	line, err := log.ReadString('\n')
	address, parseErr := netip.ParseAddrPort(strings.TrimSpace(line))
	if err != nil || parseErr != nil || !address.Addr().IsLoopback() || address.Port() == 0 {
		t.Fatal("inventory service unavailable")
	}
	return "http://" + address.String()
}
