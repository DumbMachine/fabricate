package highlevel

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/highlevel/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func embeddedSpec() []byte {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("highlevel: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("highlevel: marshal embedded OpenAPI: %v", err))
	}
	return raw
}

func (*Resource) Descriptor() httpresource.Descriptor {
	return httpresource.Descriptor{
		ID: "highlevel", DisplayName: "HighLevel", Version: "2021-07-28", OpenAPIVersion: "3.0.0",
		OpenAPIDigest: scenario.Digest(embeddedSpec()), ScenarioVersion: 1,
		ProviderHosts: []string{"services.leadconnectorhq.com"},
		SDK:           httpresource.SDKDescriptor{Package: "curl", Language: "http", DirectTest: true, ProxyTest: true},
	}
}

func (*Resource) Contract() httpresource.Contract {
	return httpresource.Contract{OpenAPIJSON: embeddedSpec(), ScenarioJSON: append([]byte(nil), scenarioSchema...)}
}

func (*Resource) Scenarios() httpresource.ScenarioCodec { return scenarioCodec{} }

func (*Resource) ScenarioDocuments() ([]scenario.Document, error) {
	return scenario.Embedded(builtInScenarios)
}

func (*Resource) Scenario(id string) (scenario.Document, error) {
	return scenario.LookupEmbedded(builtInScenarios, id, "highlevel")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
