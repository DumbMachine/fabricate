package console

import (
	"strings"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/sandboxui"
	"github.com/dumbmachine/fabricate/scenario"
)

// scenarioHit is the one answer to "what is this scenario, and can it start?"
// Registered API scenarios win. A product-screen document is included only
// when its resource is not registered and it has an app.
type scenarioHit struct {
	Doc         scenario.Document
	DisplayName string
	Hosts       []string
	Runnable    bool
	AppURL      string
	AppName     string
}

func listScenarios(registry *httpresource.Registry) ([]scenarioHit, error) {
	hits := []scenarioHit{}
	for _, descriptor := range registry.Descriptors() {
		resource, ok := registry.Get(descriptor.ID)
		if !ok {
			continue
		}
		docs, err := resource.ScenarioDocuments()
		if err != nil {
			return nil, err
		}
		for _, doc := range docs {
			hits = append(hits, registryHit(registry, doc))
		}
	}
	uiDocs, err := sandboxui.Documents()
	if err != nil {
		return nil, err
	}
	for _, doc := range uiDocs {
		if _, registered := registry.Get(doc.Resource); registered {
			continue
		}
		hit, ok := productHit(doc)
		if !ok {
			continue
		}
		hits = append(hits, hit)
	}
	return hits, nil
}

func openScenario(registry *httpresource.Registry, id string) (scenarioHit, error) {
	id = strings.TrimSpace(id)
	resourceID, _, ok := strings.Cut(id, ".")
	if !ok || resourceID == "" {
		return scenarioHit{}, errUnknownScenario(id)
	}
	if resource, registered := registry.Get(resourceID); registered {
		docs, err := resource.ScenarioDocuments()
		if err != nil {
			return scenarioHit{}, err
		}
		doc, found := scenario.Lookup(docs, id)
		if !found {
			return scenarioHit{}, errUnknownScenario(id)
		}
		return registryHit(registry, doc), nil
	}
	doc, found := sandboxui.Lookup(id)
	if !found || doc.Resource != resourceID {
		return scenarioHit{}, errUnknownScenario(id)
	}
	hit, ok := productHit(doc)
	if !ok {
		return scenarioHit{}, errUnknownScenario(id)
	}
	return hit, nil
}

func registryHit(registry *httpresource.Registry, doc scenario.Document) scenarioHit {
	name := resourceDisplayName(registry, doc.Resource)
	hit := scenarioHit{
		Doc:         doc,
		DisplayName: name,
		Hosts:       providerHosts(registry, doc.Resource),
		Runnable:    true,
	}
	if app, ok := sandboxui.LookupApp(doc.Resource); ok {
		hit.AppURL = sandboxui.AppPath(doc.Resource, doc.ID)
		hit.AppName = app.DisplayName
		if name == "" || name == doc.Resource {
			hit.DisplayName = app.DisplayName
		}
	}
	return hit
}

func productHit(doc scenario.Document) (scenarioHit, bool) {
	app, ok := sandboxui.LookupApp(doc.Resource)
	if !ok {
		return scenarioHit{}, false
	}
	return scenarioHit{
		Doc:         doc,
		DisplayName: app.DisplayName,
		Hosts:       []string{},
		Runnable:    false,
		AppURL:      sandboxui.AppPath(doc.Resource, doc.ID),
		AppName:     app.DisplayName,
	}, true
}
