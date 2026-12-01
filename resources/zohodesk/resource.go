package zohodesk

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/zohodesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

// UnimplementedZohoDesk is Zoho Desk's answer to an unknown API path.
var UnimplementedZohoDesk = httpresource.UnimplementedResponse{
	Status: http.StatusNotFound, ContentType: "application/json;charset=UTF-8",
	Body: `{"errorCode":"URL_NOT_FOUND","message":"The URL you requested could not be found in our server."}`,
}

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("zohodesk: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("zohodesk: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "zohodesk", DisplayName: "Zoho Desk", Version: resourceVersion, OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		// The Desk API is served per data center.
		ProviderHosts: []string{"desk.zoho.com", "desk.zoho.eu", "desk.zoho.in", "desk.zoho.com.au"},
		HostPrefixes: map[string]string{
			"desk.zoho.com": "/api/v1/", "desk.zoho.eu": "/api/v1/", "desk.zoho.in": "/api/v1/", "desk.zoho.com.au": "/api/v1/",
		},
		// Zoho accounts mint the OAuth tokens Desk accepts, per data center.
		ProxyRoutes: []httpresource.ProxyRoute{
			{Host: "accounts.zoho.com", PathPrefix: "/oauth/v2/token", OAuthToken: true},
			{Host: "accounts.zoho.eu", PathPrefix: "/oauth/v2/token", OAuthToken: true},
			{Host: "accounts.zoho.in", PathPrefix: "/oauth/v2/token", OAuthToken: true},
			{Host: "accounts.zoho.com.au", PathPrefix: "/oauth/v2/token", OAuthToken: true},
		},
		TokenSchemes:  []string{"Zoho-oauthtoken"},
		Unimplemented: &UnimplementedZohoDesk,
		SDK:           httpresource.SDKDescriptor{Package: "curl", Language: "http", DirectTest: true, ProxyTest: true},
	}
}

func (*Resource) Contract() httpresource.Contract {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(err)
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	}
	return httpresource.Contract{OpenAPIJSON: raw, ScenarioJSON: append([]byte(nil), scenarioSchema...)}
}

func (*Resource) Scenarios() httpresource.ScenarioCodec { return scenarioCodec{} }

func (*Resource) ScenarioDocuments() ([]scenario.Document, error) {
	return scenario.Embedded(builtInScenarios)
}

func (*Resource) Scenario(id string) (scenario.Document, error) {
	return scenario.LookupEmbedded(builtInScenarios, id, "zohodesk")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
