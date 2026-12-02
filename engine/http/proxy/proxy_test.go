package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyInterceptsGmailAndInjectsSyntheticToken(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/gmail/v1/users/me/profile" || request.URL.RawQuery != "alt=json" {
			t.Fatalf("unexpected request URI %s", request.URL.RequestURI())
		}
		if got := request.Header.Get("Authorization"); got != "Bearer synthetic" {
			t.Fatalf("authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"emailAddress":"support@acme.example"}`)
	}))
	defer backend.Close()

	p, err := Start(t.TempDir(), []Route{{Host: "gmail.googleapis.com", Target: backend.URL, Token: "synthetic"}}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	request, _ := http.NewRequest(http.MethodGet, "https://gmail.googleapis.com/gmail/v1/users/me/profile?alt=json", nil)
	request.Header.Set("Authorization", "Bearer production-shaped-token")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
}

func TestInterceptedHostsAreUniqueAndSorted(t *testing.T) {
	p := &Proxy{routes: []compiledRoute{
		{Route: Route{Host: "www.googleapis.com"}},
		{Route: Route{Host: "gmail.googleapis.com"}},
		{Route: Route{Host: "www.googleapis.com", PathPrefix: "/gmail/"}},
	}}
	hosts := p.InterceptedHosts()
	if got, want := strings.Join(hosts, ","), "gmail.googleapis.com,www.googleapis.com"; got != want {
		t.Fatalf("hosts = %q, want %q", got, want)
	}
}

func TestProxyMintsTokenUsedByService(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer synthetic" {
			t.Fatalf("wrong token")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	p, err := Start(t.TempDir(), []Route{
		{Host: "oauth2.googleapis.com", PathPrefix: "/token", Token: "synthetic", OAuthToken: true},
		{Host: "gmail.googleapis.com", Target: backend.URL, Token: "synthetic"},
	}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	response, err := client.Post("https://oauth2.googleapis.com/token", "application/x-www-form-urlencoded",
		strings.NewReader("grant_type=refresh_token&refresh_token=existing-refresh"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"access_token":"synthetic"`) {
		t.Fatalf("token response = %d %s", response.StatusCode, body)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://gmail.googleapis.com/gmail/v1/users/me/profile", nil)
	request.Header.Set("Authorization", "Bearer synthetic")
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("gmail status = %d", response.StatusCode)
	}
}

func TestProxyRejectsUnknownHostInStrictMode(t *testing.T) {
	p, err := Start(t.TempDir(), []Route{{Host: "gmail.googleapis.com", Target: "http://127.0.0.1:1", Token: "synthetic"}}, nil, Options{RejectUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	_, err = client.Get("https://api.stripe.com/v1/customers")
	if err == nil || !strings.Contains(err.Error(), "Forbidden") {
		t.Fatalf("expected forbidden proxy error, got %v", err)
	}
}

func TestProxyAllowsExplicitPassthroughHost(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "live-but-explicit")
	}))
	defer server.Close()
	p, err := Start(t.TempDir(), []Route{{Host: "gmail.googleapis.com", Target: "http://127.0.0.1:1", Token: "synthetic"}}, nil, Options{Passthrough: []string{"127.0.0.1"}, RejectUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	proxyURL, _ := url.Parse(p.URL)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	client := &http.Client{Transport: transport}
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "live-but-explicit" {
		t.Fatalf("body = %q", body)
	}
}

func TestProxyPassesThroughUnmappedHostByDefault(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "live-through-default")
	}))
	defer server.Close()
	p, err := Start(t.TempDir(), []Route{{Host: "gmail.googleapis.com", Target: "http://127.0.0.1:1", Token: "synthetic"}}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	proxyURL, _ := url.Parse(p.URL)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	response, err := (&http.Client{Transport: transport}).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "live-through-default" {
		t.Fatalf("body = %q", body)
	}
}

func proxyClient(t *testing.T, p *Proxy) *http.Client {
	t.Helper()
	caPEM, err := os.ReadFile(p.CAPath)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to load CA")
	}
	proxyURL, _ := url.Parse(p.URL)
	return &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}}
}

func TestProxyForwardsDeclaredIdentityTokensOnly(t *testing.T) {
	seen := make(chan string, 4)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		seen <- request.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	p, err := Start(t.TempDir(), []Route{{
		Host: "slack.com", Target: backend.URL, Token: "synthetic", IdentityPrefixes: []string{"xoxp-fab-"},
	}}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	for sent, want := range map[string]string{
		"Bearer xoxp-fab-daniel":      "Bearer xoxp-fab-daniel", // sandbox identity passes through
		"Bearer xoxp-production-real": "Bearer synthetic",       // a production token never reaches the resource
		"Bearer synthetic":            "Bearer synthetic",
		"":                            "Bearer synthetic",
	} {
		request, _ := http.NewRequest(http.MethodPost, "https://slack.com/api/auth.test", nil)
		if sent != "" {
			request.Header.Set("Authorization", sent)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if got := <-seen; got != want {
			t.Fatalf("sent %q, resource saw %q, want %q", sent, got, want)
		}
	}
}

// A route that declares a vendor token scheme keeps it, with the service
// token; an undeclared scheme still becomes Bearer.
func TestProxyKeepsDeclaredTokenScheme(t *testing.T) {
	seen := make(chan string, 2)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		seen <- request.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	p, err := Start(t.TempDir(), []Route{
		{Host: "desk.zoho.com", Target: backend.URL, Token: "synthetic", TokenSchemes: []string{"Zoho-oauthtoken"}},
		{Host: "accounts.zoho.com", PathPrefix: "/oauth/v2/token", Token: "synthetic", OAuthToken: true},
	}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	for incoming, want := range map[string]string{
		"Zoho-oauthtoken 1000.production": "Zoho-oauthtoken synthetic",
		"Bearer 1000.production":          "Bearer synthetic",
	} {
		request, _ := http.NewRequest(http.MethodGet, "https://desk.zoho.com/api/v1/myinfo", nil)
		request.Header.Set("Authorization", incoming)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if got := <-seen; got != want {
			t.Errorf("%q reached the resource as %q, want %q", incoming, got, want)
		}
	}
	response, err := client.Post("https://accounts.zoho.com/oauth/v2/token", "application/x-www-form-urlencoded",
		strings.NewReader("grant_type=refresh_token&refresh_token=1000.refresh&client_id=c&client_secret=s"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"access_token":"synthetic"`) {
		t.Fatalf("zoho token response = %d %s", response.StatusCode, body)
	}
}

func TestProxyAnswersClientCredentialsGrant(t *testing.T) {
	p, err := Start(t.TempDir(), []Route{
		{Host: "api.helpscout.net", PathPrefix: "/v2/oauth2/token", Token: "synthetic", OAuthToken: true},
	}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	client := proxyClient(t, p)
	for body, want := range map[string]int{
		"grant_type=client_credentials&client_id=app&client_secret=secret": http.StatusOK,
		"grant_type=client_credentials":                                    http.StatusBadRequest,
		"grant_type=password&username=a&password=b":                        http.StatusBadRequest,
	} {
		response, err := client.Post("https://api.helpscout.net/v2/oauth2/token", "application/x-www-form-urlencoded", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s = %d %s, want %d", body, response.StatusCode, raw, want)
		}
	}
}

// A client that takes SSL_CERT_FILE as its whole trust store must still
// trust real hosts (passed through, or reached without the proxy) and the
// proxy's own certificates. NODE_EXTRA_CA_CERTS adds to Node's roots, so it
// names the CA alone.
func TestTrustStoreVariablesKeepSystemRoots(t *testing.T) {
	roots := filepath.Join(t.TempDir(), "roots.pem")
	system, err := os.ReadFile(proxyTestSystemRoots(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roots, system, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", roots)
	p, err := Start(t.TempDir(), []Route{{Host: "gmail.googleapis.com", Target: "http://127.0.0.1:1"}}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	env := p.Environment()
	for _, name := range []string{"SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "GIT_SSL_CAINFO"} {
		if env[name] != p.BundlePath {
			t.Fatalf("%s = %q, want the bundle", name, env[name])
		}
	}
	if env["NODE_EXTRA_CA_CERTS"] != p.CAPath {
		t.Fatalf("NODE_EXTRA_CA_CERTS = %q, want the CA alone", env["NODE_EXTRA_CA_CERTS"])
	}
	bundle, err := os.ReadFile(p.BundlePath)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := os.ReadFile(p.CAPath)
	if !bytes.HasPrefix(bundle, system) || !bytes.HasSuffix(bundle, ca) {
		t.Fatal("bundle must hold the system roots followed by the proxy CA")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(bundle) || len(pool.Subjects()) < 2 { //nolint:staticcheck // counting roots in a test
		t.Fatalf("bundle parsed to %d roots", len(pool.Subjects())) //nolint:staticcheck
	}
}

func proxyTestSystemRoots(t *testing.T) string {
	t.Helper()
	for _, path := range systemRootFiles {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	t.Skip("no system root bundle on this machine")
	return ""
}
