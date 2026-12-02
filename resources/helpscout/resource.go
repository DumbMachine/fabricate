package helpscout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/helpscout/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

// UnimplementedHelpScout is Help Scout's answer to an unknown API path.
var UnimplementedHelpScout = httpresource.UnimplementedResponse{
	Status: http.StatusNotFound, ContentType: "application/hal+json;charset=UTF-8",
	Body: `{"logRef":"fabricate","message":"Resource not found"}`,
}

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("helpscout: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("helpscout: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "helpscout", DisplayName: "Help Scout", Version: resourceVersion, OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		// One API host serves every account; its OAuth token endpoint is on it too.
		ProviderHosts: []string{"api.helpscout.net"},
		Unimplemented: &UnimplementedHelpScout,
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
	return scenario.LookupEmbedded(builtInScenarios, id, "helpscout")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
