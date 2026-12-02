package googledrive

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/googledrive/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Sprintf("googledrive: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("googledrive: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "googledrive", DisplayName: "Google Drive", Version: "v3", OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		ProviderHosts: []string{"www.googleapis.com"},
		Unimplemented: &httpresource.UnimplementedGoogle,
		HostPrefixes:  map[string]string{"www.googleapis.com": "/drive/"},
		// Google API clients refresh their access token first; the proxy
		// answers it so a connected client never reaches Google.
		ProxyRoutes: []httpresource.ProxyRoute{{
			Host: "oauth2.googleapis.com", PathPrefix: "/token", OAuthToken: true,
		}},
		SDK: httpresource.SDKDescriptor{Package: "curl", Language: "http", DirectTest: true, ProxyTest: true},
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
	return scenario.LookupEmbedded(builtInScenarios, id, "googledrive")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
