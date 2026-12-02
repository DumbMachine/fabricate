package sandboxui

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/dumbmachine/fabricate/scenario"
)

//go:embed all:scenarios
var scenarioFiles embed.FS

var (
	scenarioOnce sync.Once
	scenarioDocs []scenario.Document
	scenarioErr  error
)

// Documents returns scenario documents that exist only so a product screen can
// show them. API resources keep their own scenarios. Files live in
// scenarios/<resource>/*.json and the document's $resource must match the
// directory name.
func Documents() ([]scenario.Document, error) {
	scenarioOnce.Do(func() {
		scenarioDocs, scenarioErr = loadDocuments()
	})
	if scenarioErr != nil {
		return nil, scenarioErr
	}
	out := make([]scenario.Document, len(scenarioDocs))
	copy(out, scenarioDocs)
	return out, nil
}

func Lookup(id string) (scenario.Document, bool) {
	docs, err := Documents()
	if err != nil {
		return scenario.Document{}, false
	}
	return scenario.Lookup(docs, id)
}

func loadDocuments() ([]scenario.Document, error) {
	resources, err := fs.ReadDir(scenarioFiles, "scenarios")
	if err != nil {
		return nil, fmt.Errorf("sandbox ui: list scenarios: %w", err)
	}
	docs := make([]scenario.Document, 0)
	seen := map[string]struct{}{}
	for _, resource := range resources {
		if !resource.IsDir() {
			continue
		}
		dir := "scenarios/" + resource.Name()
		entries, err := fs.ReadDir(scenarioFiles, dir)
		if err != nil {
			return nil, fmt.Errorf("sandbox ui: list %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			path := dir + "/" + entry.Name()
			raw, err := fs.ReadFile(scenarioFiles, path)
			if err != nil {
				return nil, fmt.Errorf("sandbox ui: read %s: %w", path, err)
			}
			doc, err := scenario.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("sandbox ui: parse %s: %w", path, err)
			}
			if doc.Resource != resource.Name() {
				return nil, fmt.Errorf("sandbox ui: %s declares resource %s", path, doc.Resource)
			}
			if _, ok := seen[doc.ID]; ok {
				return nil, fmt.Errorf("sandbox ui: duplicate scenario %s", doc.ID)
			}
			seen[doc.ID] = struct{}{}
			docs = append(docs, doc)
		}
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })
	return docs, nil
}
