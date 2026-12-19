// Package cluster turns one Kubernetes deployment on and off, as the pod's own
// service account.
package cluster

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const account = "/var/run/secrets/kubernetes.io/serviceaccount"

// Client is the Kubernetes API and the folder the pod's credentials are in.
type Client struct {
	URL  string
	Dir  string
	HTTP *http.Client
}

// New returns a client for the cluster the bot runs in.
func New() (*Client, error) {
	ca, err := os.ReadFile(filepath.Join(account, "ca.crt"))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("no certificates in the service account's ca.crt")
	}
	return &Client{
		URL: "https://kubernetes.default.svc", Dir: account,
		// Discord waits 3 seconds for an answer.
		HTTP: &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		}},
	}, nil
}

// Link is a deployment that's on (one pod) or off (none).
type Link struct {
	*Client
	Namespace, Deployment string
}

// Set turns the link on or off.
func (l Link) Set(ctx context.Context, on bool) error {
	n := 0
	if on {
		n = 1
	}
	_, err := l.scale(ctx, http.MethodPatch, fmt.Sprintf(`{"spec":{"replicas":%d}}`, n))
	return err
}

// On is whether the link is meant to be on.
func (l Link) On(ctx context.Context) (bool, error) {
	n, err := l.scale(ctx, http.MethodGet, "")
	return n > 0, err
}

func (l Link) scale(ctx context.Context, method, body string) (int, error) {
	token, err := os.ReadFile(filepath.Join(l.Dir, "token")) // it's replaced now and then
	if err != nil {
		return 0, err
	}
	u := fmt.Sprintf("%s/apis/apps/v1/namespaces/%s/deployments/%s/scale", l.URL, url.PathEscape(l.Namespace), url.PathEscape(l.Deployment))
	req, err := http.NewRequestWithContext(ctx, method, u, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	if body != "" {
		req.Header.Set("Content-Type", "application/merge-patch+json")
	}
	resp, err := l.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("kubernetes answered %s: %.300s", resp.Status, b)
	}
	if err != nil {
		return 0, err
	}
	var out struct {
		Spec struct {
			Replicas int `json:"replicas"` // left out when it's 0
		} `json:"spec"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return 0, err
	}
	return out.Spec.Replicas, nil
}
