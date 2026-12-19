package cluster

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLink(t *testing.T) {
	spec := `{"replicas":1}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/apps/v1/namespaces/ns/deployments/link/scale" || r.Header.Get("Authorization") != "Bearer s" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPatch {
			b, _ := io.ReadAll(r.Body)
			switch string(b) + r.Header.Get("Content-Type") {
			case `{"spec":{"replicas":0}}application/merge-patch+json`:
				spec = `{}` // how Kubernetes says 0
			case `{"spec":{"replicas":1}}application/merge-patch+json`:
				spec = `{"replicas":1}`
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		_, _ = fmt.Fprintf(w, `{"kind":"Scale","spec":%s}`, spec)
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c := &Client{URL: srv.URL, Dir: dir, HTTP: srv.Client()}
	l := Link{c, "ns", "link"}
	for _, want := range []bool{false, true} {
		if err := l.Set(ctx, want); err != nil {
			t.Fatal(err)
		}
		if on, err := l.On(ctx); err != nil || on != want {
			t.Errorf("on = %v, %v; want %v", on, err, want)
		}
	}
	other := Link{c, "ns", "other"}
	if other.Set(ctx, false) == nil {
		t.Error("a refusal passed for a cut")
	}
	if _, err := other.On(ctx); err == nil {
		t.Error("a refusal passed for off")
	}
}
