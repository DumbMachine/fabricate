package googlecalendar

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/googlecalendar/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("googlecalendar: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("googlecalendar: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "googlecalendar", DisplayName: "Google Calendar", Version: "v3", OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		ProviderHosts: []string{"www.googleapis.com"},
		Unimplemented: &httpresource.UnimplementedGoogle,
		HostPrefixes:  map[string]string{"www.googleapis.com": "/calendar/"},
		ProxyRoutes: []httpresource.ProxyRoute{{
			Host: "oauth2.googleapis.com", PathPrefix: "/token", OAuthToken: true,
		}},
		SDK: httpresource.SDKDescriptor{Package: "googleapis", Language: "javascript", DirectTest: true, ProxyTest: true},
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
	return scenario.LookupEmbedded(builtInScenarios, id, "googlecalendar")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
