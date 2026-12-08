package sandboxui

import (
	"embed"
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
		scenarioDocs, scenarioErr = scenario.EmbeddedGrouped(scenarioFiles)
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
