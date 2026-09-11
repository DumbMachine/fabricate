package monid

import (
	"strings"

	"github.com/dumbmachine/fabricate/resources/monid/generated"
)

type catalogEndpoint struct {
	Provider              string                   `json:"provider"`
	ProviderName          string                   `json:"providerName,omitempty"`
	ProviderDescription   string                   `json:"providerDescription,omitempty"`
	Endpoint              string                   `json:"endpoint"`
	Description           string                   `json:"description"`
	Summary               string                   `json:"summary,omitempty"`
	Method                string                   `json:"method,omitempty"`
	Input                 *generated.EndpointInput `json:"input,omitempty"`
	Price                 *generated.Price         `json:"price,omitempty"`
	DocURL                string                   `json:"docUrl,omitempty"`
	Notes                 []string                 `json:"notes,omitempty"`
	Tags                  []string                 `json:"tags"`
	Categories            []string                 `json:"categories"`
	SupportedX402Networks []string                 `json:"supportedX402Networks,omitempty"`
}

type categoryRecord struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"displayName"`
	Description string    `json:"description"`
	Kind        string    `json:"kind"`
	Provider    *string   `json:"provider,omitempty"`
	Parents     *[]string `json:"parents,omitempty"`
	Children    *[]string `json:"children,omitempty"`
}

func (c categoryRecord) public(count int) generated.Category {
	return generated.Category{
		Id:            c.ID,
		DisplayName:   c.DisplayName,
		Description:   c.Description,
		Kind:          c.Kind,
		Provider:      c.Provider,
		Parents:       c.Parents,
		Children:      c.Children,
		EndpointCount: count,
	}
}

type resultRecord struct {
	ID         string            `json:"id"`
	Provider   string            `json:"provider"`
	Endpoint   string            `json:"endpoint"`
	When       map[string]string `json:"when"`
	HTTPStatus int               `json:"httpStatus"`
	Output     any               `json:"output"`
	Error      generated.JSONMap `json:"error,omitempty"`
}

func (e catalogEndpoint) inspect() generated.InspectResponse {
	view := generated.InspectResponse{
		Id:           e.Provider + ":" + e.Endpoint,
		Provider:     e.Provider,
		Endpoint:     e.Endpoint,
		Description:  e.Description,
		Input:        e.Input,
		Price:        e.Price,
		Tags:         stringsOrEmpty(e.Tags),
		ProviderName: optionalString(e.ProviderName),
		Method:       optionalString(e.Method),
		Summary:      optionalString(e.Summary),
		DocUrl:       optionalString(e.DocURL),
	}
	if len(e.Notes) > 0 {
		notes := e.Notes
		view.Notes = &notes
	}
	return view
}

func (e catalogEndpoint) public() generated.PublicEndpoint {
	tags := stringsOrEmpty(e.Tags)
	categories := stringsOrEmpty(e.Categories)
	networks := stringsOrEmpty(e.SupportedX402Networks)
	return generated.PublicEndpoint{
		Provider:                   e.Provider,
		Endpoint:                   e.Endpoint,
		Price:                      e.Price,
		ProviderDisplayName:        optionalString(e.ProviderName),
		ProviderDisplayDescription: optionalString(e.ProviderDescription),
		DisplayName:                optionalString(e.Summary),
		DisplayDescription:         optionalString(e.Description),
		Tags:                       &tags,
		Categories:                 &categories,
		SupportedX402Networks:      &networks,
	}
}

func (e catalogEndpoint) discover(score float32) generated.DiscoverResult {
	breakdown := generated.JSONMap{"querierScore": score}
	return generated.DiscoverResult{
		Provider:       e.Provider,
		ProviderName:   optionalString(e.ProviderName),
		Endpoint:       e.Endpoint,
		Description:    e.Description,
		Score:          score,
		Tags:           stringsOrEmpty(e.Tags),
		Price:          e.Price,
		ScoreBreakdown: &breakdown,
	}
}

func (e catalogEndpoint) score(query string) float32 {
	tokens := strings.Fields(strings.ToLower(query))
	if len(tokens) == 0 {
		return 0
	}
	haystack := strings.ToLower(strings.Join([]string{
		e.Provider, e.ProviderName, e.Endpoint, e.Summary, e.Description,
		strings.Join(e.Tags, " "), strings.Join(e.Categories, " "),
	}, " "))
	matched := 0
	for _, token := range tokens {
		if strings.Contains(haystack, token) {
			matched++
		}
	}
	return float32(matched) / float32(len(tokens))
}

func (e catalogEndpoint) hasCategory(wanted string) bool {
	if e.Provider == wanted {
		return true
	}
	for _, category := range e.Categories {
		if category == wanted {
			return true
		}
	}
	return false
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func stringsOrEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
