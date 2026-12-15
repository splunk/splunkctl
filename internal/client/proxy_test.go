package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/splunk/splunkctl/internal/client"
	"github.com/splunk/splunkctl/internal/config"
)

const (
	proxyHelperEnv   = "SPLUNKCTL_PROXY_HELPER"
	proxyHelperHost  = "http://splunk.invalid:8089"
	proxyHelperNoEnv = "SPLUNKCTL_PROXY_HELPER_NOPROXY"
)

// Go reads HTTP_PROXY/HTTPS_PROXY/NO_PROXY once per process and never proxies
// loopback targets, so t.Setenv cannot exercise proxy selection in-process.
// Each case re-runs this test binary as a child with a controlled environment
// and a non-loopback target, and counts the requests that reach a local proxy.
func TestClient_ProxySelection(t *testing.T) {
	tests := []struct {
		name        string
		env         []string
		noProxyFlag bool
		wantHits    int32
		wantSuccess bool
	}{
		{name: "HTTP_PROXY is used by default", env: []string{"HTTP_PROXY={proxy}"}, wantHits: 1, wantSuccess: true},
		{name: "lowercase http_proxy is used", env: []string{"http_proxy={proxy}"}, wantHits: 1, wantSuccess: true},
		{name: "NO_PROXY excludes the Splunk host", env: []string{"HTTP_PROXY={proxy}", "NO_PROXY=splunk.invalid"}, wantHits: 0},
		{name: "WithoutProxy ignores HTTP_PROXY", env: []string{"HTTP_PROXY={proxy}"}, noProxyFlag: true, wantHits: 0},
		{name: "no proxy variables connects directly", wantHits: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			var gotHost, gotAuth string
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				gotHost = r.URL.Host
				gotAuth = r.Header.Get("Authorization")
				w.Write([]byte(`{"entry":[]}`))
			}))
			defer proxy.Close()

			cmd := exec.Command(os.Args[0], "-test.run=^TestClientProxyHelperProcess$")
			cmd.Env = append(cleanProxyEnv(os.Environ()), proxyHelperEnv+"=1")
			if tt.noProxyFlag {
				cmd.Env = append(cmd.Env, proxyHelperNoEnv+"=1")
			}
			for _, e := range tt.env {
				cmd.Env = append(cmd.Env, strings.ReplaceAll(e, "{proxy}", proxy.URL))
			}
			out, err := cmd.CombinedOutput()
			if tt.wantSuccess && err != nil {
				t.Fatalf("child request failed: %v\n%s", err, out)
			}
			if !tt.wantSuccess && err == nil {
				t.Fatalf("expected the direct connection to %s to fail\n%s", proxyHelperHost, out)
			}
			if got := hits.Load(); got != tt.wantHits {
				t.Fatalf("proxy received %d requests, want %d\n%s", got, tt.wantHits, out)
			}
			if tt.wantHits > 0 {
				if gotHost != "splunk.invalid:8089" {
					t.Errorf("proxy saw target host %q, want splunk.invalid:8089", gotHost)
				}
				if gotAuth != "Bearer tok" {
					t.Errorf("proxy saw Authorization %q, want the bearer token forwarded", gotAuth)
				}
			}
		})
	}
}

// TestClientProxyHelperProcess is the child half of TestClient_ProxySelection.
// It does nothing in a normal test run.
func TestClientProxyHelperProcess(t *testing.T) {
	if os.Getenv(proxyHelperEnv) == "" {
		t.Skip("helper process for TestClient_ProxySelection")
	}
	var opts []client.Option
	if os.Getenv(proxyHelperNoEnv) != "" {
		opts = append(opts, client.WithoutProxy())
	}
	c := client.NewWithWriteCheck(&config.Config{Host: proxyHelperHost, Token: "tok"}, nil, 5, "dev", "", "", opts...)
	if _, err := c.Do(context.Background(), client.Request{Method: "GET", Path: "/data/indexes/"}); err != nil {
		t.Fatal(err)
	}
}

func cleanProxyEnv(env []string) []string {
	var out []string
	for _, e := range env {
		k := strings.ToUpper(strings.SplitN(e, "=", 2)[0])
		if k == "HTTP_PROXY" || k == "HTTPS_PROXY" || k == "NO_PROXY" || k == "ALL_PROXY" || k == "REQUEST_METHOD" {
			continue
		}
		out = append(out, e)
	}
	return out
}
