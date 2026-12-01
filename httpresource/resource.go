// Package httpresource is the provider-independent contract implemented by
// compiled HTTP resources such as Gmail. It intentionally contains no CLI or
// supervisor concerns.
package httpresource

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/dumbmachine/fabricate/scenario"
)

type Descriptor struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	Version         string   `json:"version"`
	OpenAPIVersion  string   `json:"openapi_version"`
	OpenAPIDigest   string   `json:"openapi_digest"`
	ScenarioVersion int      `json:"scenario_version"`
	ProviderHosts   []string `json:"provider_hosts"`
	// HostPrefixes narrows a shared provider host to a path prefix so two
	// resources can share a hostname. The key is a ProviderHosts entry. The
	// value is "/" or a slash-bounded prefix such as "/books/". Hosts absent
	// from the map claim the whole host.
	HostPrefixes map[string]string `json:"host_prefixes,omitempty"`
	// ProxyRoutes are claims outside ProviderHosts, such as an OAuth token host.
	ProxyRoutes []ProxyRoute  `json:"proxy_routes,omitempty"`
	SDK         SDKDescriptor `json:"sdk"`
	// Unimplemented is the upstream's answer for a method or path the
	// resource does not serve. Nil uses DefaultUnimplemented. See
	// UnimplementedResponse.
	Unimplemented *UnimplementedResponse `json:"-"`
	// IdentityTokenPrefixes name sandbox credentials a client may present
	// itself, such as per-user tokens a scenario defines. Through the proxy,
	// a bearer token with one of these prefixes reaches the resource as sent,
	// so a test can act as that identity. Any other Authorization value is
	// still replaced with the service token. Choose prefixes no production
	// credential carries (for example "xoxp-fab-").
	IdentityTokenPrefixes []string `json:"-"`
	// TokenSchemes are Authorization schemes the upstream requires instead
	// of Bearer (Zoho: "Zoho-oauthtoken"). Through the proxy, a request sent
	// with one of these schemes keeps it, carrying the service token, so the
	// resource can reject a client that uses the wrong scheme. Any other
	// scheme still becomes "Bearer <service token>".
	TokenSchemes []string `json:"token_schemes,omitempty"`
}

type ProxyRoute struct {
	Host       string `json:"host"`
	PathPrefix string `json:"path_prefix"`
	OAuthToken bool   `json:"oauth_token,omitempty"`
}

type SDKDescriptor struct {
	Package    string `json:"package,omitempty"`
	Language   string `json:"language,omitempty"`
	DirectTest bool   `json:"direct_test"`
	ProxyTest  bool   `json:"proxy_test"`
	Exception  string `json:"exception,omitempty"`
}

type Contract struct {
	OpenAPIJSON  []byte
	ScenarioJSON []byte
}

type Resource interface {
	Descriptor() Descriptor
	Contract() Contract
	Scenarios() ScenarioCodec
	ScenarioDocuments() ([]scenario.Document, error)
	Scenario(string) (scenario.Document, error)
	NewServer(context.Context, ServerDependencies) (Server, error)
}

type ScenarioCodec interface {
	Validate(context.Context, scenario.Document) error
	Initialize(context.Context, *sql.DB) error
	Load(context.Context, *sql.DB, scenario.Document) error
	Dump(context.Context, *sql.DB, scenario.Metadata) (scenario.Document, error)
}

type ServerDependencies struct {
	DB      *sql.DB
	Clock   Clock
	IDs     IDGenerator
	Secrets SecretSource
}

type Server interface {
	Handler() http.Handler
	Close(context.Context) error
}

type Clock interface {
	Now() time.Time
}

type IDGenerator interface {
	Next(context.Context, string) (string, error)
}

type SecretSource interface {
	Get(context.Context, string) (string, error)
}

type Event struct {
	Type    string
	Subject string
	Data    json.RawMessage
}

type FixedClock struct{ Time time.Time }

func (c FixedClock) Now() time.Time { return c.Time }
