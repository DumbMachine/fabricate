package zendesk

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/zendesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

// Hosts are per-account subdomains of zendesk.com; each shipped scenario
// account is listed so the proxy can route its production hostname.
var providerHosts = []string{
	"acme.zendesk.com",
	"ledgerly.zendesk.com",
	"northpine.zendesk.com",
}

// UnimplementedZendesk is Zendesk's answer to an unknown API path.
var UnimplementedZendesk = httpresource.UnimplementedResponse{
	Status: http.StatusNotFound, ContentType: "application/json; charset=utf-8",
	Body: `{"error":"InvalidEndpoint","description":"Not found"}`,
}

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("zendesk: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("zendesk: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "zendesk", DisplayName: "Zendesk", Version: resourceVersion, OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		ProviderHosts: providerHosts,
		Unimplemented: &UnimplementedZendesk,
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
	return scenario.LookupEmbedded(builtInScenarios, id, "zendesk")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
