package slack

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/slack/generated"
	"github.com/dumbmachine/fabricate/scenario"
)

type Resource struct{}

func NewResource() *Resource { return &Resource{} }

func (*Resource) Descriptor() httpresource.Descriptor {
	spec, err := generated.GetSpec()
	if err != nil {
		panic(fmt.Sprintf("slack: embedded OpenAPI: %v", err))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		panic(fmt.Sprintf("slack: marshal embedded OpenAPI: %v", err))
	}
	return httpresource.Descriptor{
		ID: "slack", DisplayName: "Slack", Version: "v2", OpenAPIVersion: "3.0.3",
		OpenAPIDigest: scenario.Digest(raw), ScenarioVersion: 1,
		ProviderHosts:         []string{"slack.com"},
		Unimplemented:         &httpresource.UnimplementedSlack,
		IdentityTokenPrefixes: []string{"xoxp-fab-", "xoxb-fab-"},
		HostPrefixes:          map[string]string{"slack.com": "/api/"},
		SDK:                   httpresource.SDKDescriptor{Package: "curl", Language: "http", DirectTest: true, ProxyTest: true},
	}
}

func (*Resource) Contract() httpresource.Contract {
	spec, err := generated.GetSpec()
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
	return scenario.LookupEmbedded(builtInScenarios, id, "slack")
}

func (*Resource) NewServer(ctx context.Context, dependencies httpresource.ServerDependencies) (httpresource.Server, error) {
	return newServer(ctx, dependencies)
}
