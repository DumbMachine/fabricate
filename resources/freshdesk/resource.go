package freshdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/freshdesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

// UnimplementedFreshdesk is Freshdesk's answer to an unknown API path.
var UnimplementedFreshdesk = httpresource.UnimplementedResponse{
	Status: http.StatusNotFound, ContentType: "application/json; charset=utf-8",
	Body: `{"code":"invalid_url","message":"The requested URL is invalid."}`,
}

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("freshdesk: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("freshdesk: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "freshdesk", DisplayName: "Freshdesk", Version: resourceVersion, OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		// Each account is a subdomain of freshdesk.com.
		ProviderHosts: []string{"acme.freshdesk.com", "ledgerly.freshdesk.com", "northpine.freshdesk.com"},
		Unimplemented: &UnimplementedFreshdesk,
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
	return scenario.LookupEmbedded(builtInScenarios, id, "freshdesk")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
