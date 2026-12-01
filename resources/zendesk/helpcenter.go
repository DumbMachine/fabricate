package zendesk

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/dumbmachine/fabricate/resources/zendesk/generated"
)

// Help Center (the knowledge base) is a separate Zendesk API on the same
// host: categories hold sections, sections hold articles.
//
// The vendor document has both /help_center/{locale}/articles and
// /help_center/articles/{article_id}; Go's ServeMux refuses that pair as
// ambiguous, so the router holds the no-locale operations and localePath
// maps /help_center/en-us/articles/... onto them.
var localePath = regexp.MustCompile(`^/api/v2/help_center/([a-z]{2}(?:-[a-z0-9]{2,4})?)/(articles|sections|categories)(/.*)?$`)

func withLocalePaths(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m := localePath.FindStringSubmatch(r.URL.Path); m != nil && m[2]+m[3] != "articles/search" {
			clone := r.Clone(r.Context())
			clone.URL.Path = "/api/v2/help_center/" + m[2] + m[3]
			clone.URL.RawPath = ""
			q := clone.URL.Query()
			if q.Get("locale") == "" {
				q.Set("locale", m[1])
			}
			clone.URL.RawQuery = q.Encode()
			r = clone
		}
		next.ServeHTTP(w, r)
	})
}

type hcCategory struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Position    int    `json:"position,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type hcSection struct {
	ID          int64  `json:"id"`
	CategoryID  int64  `json:"category_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Position    int    `json:"position,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type hcArticle struct {
	ID         int64    `json:"id"`
	SectionID  int64    `json:"section_id"`
	AuthorID   int64    `json:"author_id"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	LabelNames []string `json:"label_names,omitempty"`
	Draft      bool     `json:"draft,omitempty"`
	Promoted   bool     `json:"promoted,omitempty"`
	Position   int      `json:"position,omitempty"`
	Locale     string   `json:"locale,omitempty"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
}

func validateHelpCenter(state fixtureState, users map[int64]bool) error {
	categories, sections, articles := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, c := range state.HCCategories {
		if c.ID <= 0 || categories[c.ID] {
			return fmt.Errorf("zendesk scenario: help center category id %d is missing or duplicated", c.ID)
		}
		categories[c.ID] = true
	}
	for _, s := range state.HCSections {
		if s.ID <= 0 || sections[s.ID] {
			return fmt.Errorf("zendesk scenario: help center section id %d is missing or duplicated", s.ID)
		}
		if !categories[s.CategoryID] {
			return fmt.Errorf("zendesk scenario: section %d references unknown category %d", s.ID, s.CategoryID)
		}
		sections[s.ID] = true
	}
	for _, a := range state.HCArticles {
		if a.ID <= 0 || articles[a.ID] {
			return fmt.Errorf("zendesk scenario: article id %d is missing or duplicated", a.ID)
		}
		if !sections[a.SectionID] {
			return fmt.Errorf("zendesk scenario: article %d references unknown section %d", a.ID, a.SectionID)
		}
		if !users[a.AuthorID] {
			return fmt.Errorf("zendesk scenario: article %d references unknown author %d", a.ID, a.AuthorID)
		}
		articles[a.ID] = true
	}
	return nil
}

func loadHelpCenter(ctx context.Context, tx *sql.Tx, state fixtureState) error {
	for _, table := range []string{"hc_articles", "hc_sections", "hc_categories"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	put := func(query string, row any, args ...any) error {
		body, err := json.Marshal(row)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, query, append(args, string(body))...)
		return err
	}
	for _, c := range state.HCCategories {
		if err := put("INSERT INTO hc_categories(id, body) VALUES(?, ?)", c, c.ID); err != nil {
			return fmt.Errorf("zendesk scenario: insert category %d: %w", c.ID, err)
		}
	}
	for _, s := range state.HCSections {
		if err := put("INSERT INTO hc_sections(id, category_id, body) VALUES(?, ?, ?)", s, s.ID, s.CategoryID); err != nil {
			return fmt.Errorf("zendesk scenario: insert section %d: %w", s.ID, err)
		}
	}
	for _, a := range state.HCArticles {
		if err := put("INSERT INTO hc_articles(id, section_id, body) VALUES(?, ?, ?)", a, a.ID, a.SectionID); err != nil {
			return fmt.Errorf("zendesk scenario: insert article %d: %w", a.ID, err)
		}
	}
	return nil
}

func hcRows[T any](ctx context.Context, db queryer, table, clause string, args ...any) ([]T, error) {
	var out []T
	err := eachRow(ctx, db, "SELECT body FROM "+table+" "+clause, func(scan func(...any) error) error {
		var body string
		if err := scan(&body); err != nil {
			return err
		}
		var row T
		dec := json.NewDecoder(strings.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&row); err != nil {
			return err
		}
		out = append(out, row)
		return nil
	}, args...)
	return out, err
}

func dumpHelpCenter(ctx context.Context, db queryer, state *fixtureState) error {
	var err error
	if state.HCCategories, err = hcRows[hcCategory](ctx, db, "hc_categories", "ORDER BY id"); err != nil {
		return err
	}
	if state.HCSections, err = hcRows[hcSection](ctx, db, "hc_sections", "ORDER BY id"); err != nil {
		return err
	}
	state.HCArticles, err = hcRows[hcArticle](ctx, db, "hc_articles", "ORDER BY id")
	return err
}

// ---------------------------------------------------------------- handlers

func (s *server) ListCategoriesNoLocale(ctx context.Context, _ generated.ListCategoriesNoLocaleRequestObject) (generated.ListCategoriesNoLocaleResponseObject, error) {
	return s.categories(ctx)
}

func (s *server) categories(ctx context.Context) (raw, error) {
	categories, err := hcRows[hcCategory](ctx, s.db, "hc_categories", "ORDER BY id")
	if err != nil {
		return raw{}, err
	}
	sort.SliceStable(categories, func(i, j int) bool { return categories[i].Position < categories[j].Position })
	base := info(ctx).base
	out := []any{}
	for _, c := range categories {
		out = append(out, map[string]any{
			"id": c.ID, "url": fmt.Sprintf("%s/api/v2/help_center/en-us/categories/%d.json", base, c.ID),
			"html_url": fmt.Sprintf("%s/hc/en-us/categories/%d", base, c.ID), "name": c.Name, "description": c.Description,
			"position": c.Position, "locale": "en-us", "source_locale": "en-us", "outdated": false,
			"created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
		})
	}
	return ok(hcPage(ctx, "categories", "/api/v2/help_center/categories", out)), nil
}

func (s *server) ListSectionsNoLocale(ctx context.Context, _ generated.ListSectionsNoLocaleRequestObject) (generated.ListSectionsNoLocaleResponseObject, error) {
	return s.sections(ctx)
}

func (s *server) sections(ctx context.Context) (raw, error) {
	sections, err := hcRows[hcSection](ctx, s.db, "hc_sections", "ORDER BY id")
	if err != nil {
		return raw{}, err
	}
	base := info(ctx).base
	out := []any{}
	for _, sec := range sections {
		out = append(out, map[string]any{
			"id": sec.ID, "url": fmt.Sprintf("%s/api/v2/help_center/en-us/sections/%d.json", base, sec.ID),
			"html_url": fmt.Sprintf("%s/hc/en-us/sections/%d", base, sec.ID), "category_id": sec.CategoryID,
			"name": sec.Name, "description": sec.Description, "position": sec.Position, "sorting": "manual",
			"locale": "en-us", "source_locale": "en-us", "outdated": false, "parent_section_id": nil, "theme_template": "section_page",
			"created_at": sec.CreatedAt, "updated_at": sec.UpdatedAt,
		})
	}
	return ok(hcPage(ctx, "sections", "/api/v2/help_center/sections", out)), nil
}

func (s *server) ListArticlesNoLocale(ctx context.Context, _ generated.ListArticlesNoLocaleRequestObject) (generated.ListArticlesNoLocaleResponseObject, error) {
	return s.articleList(ctx, "/api/v2/help_center/articles", func(hcArticle) bool { return true })
}

func (s *server) ListArticlesBySectionNoLocale(ctx context.Context, request generated.ListArticlesBySectionNoLocaleRequestObject) (generated.ListArticlesBySectionNoLocaleResponseObject, error) {
	id := int64(request.SectionId)
	if found, err := hcRows[hcSection](ctx, s.db, "hc_sections", "WHERE id=?", id); err != nil {
		return nil, err
	} else if len(found) == 0 {
		return notFound(), nil
	}
	return s.articleList(ctx, fmt.Sprintf("/api/v2/help_center/sections/%d/articles", id), func(a hcArticle) bool { return a.SectionID == id })
}

func (s *server) ListArticlesByCategoryNoLocale(ctx context.Context, request generated.ListArticlesByCategoryNoLocaleRequestObject) (generated.ListArticlesByCategoryNoLocaleResponseObject, error) {
	id := int64(request.CategoryId)
	sections, err := hcRows[hcSection](ctx, s.db, "hc_sections", "WHERE category_id=?", id)
	if err != nil {
		return nil, err
	}
	if categories, err := hcRows[hcCategory](ctx, s.db, "hc_categories", "WHERE id=?", id); err != nil {
		return nil, err
	} else if len(categories) == 0 {
		return notFound(), nil
	}
	in := map[int64]bool{}
	for _, sec := range sections {
		in[sec.ID] = true
	}
	return s.articleList(ctx, fmt.Sprintf("/api/v2/help_center/categories/%d/articles", id), func(a hcArticle) bool { return in[a.SectionID] })
}

func (s *server) articleList(ctx context.Context, path string, keep func(hcArticle) bool) (raw, error) {
	articles, err := hcRows[hcArticle](ctx, s.db, "hc_articles", "ORDER BY id")
	if err != nil {
		return raw{}, err
	}
	labels := splitLabels(info(ctx).query.Get("label_names"))
	base := info(ctx).base
	out := []any{}
	for _, a := range articles {
		if keep(a) && hasLabels(a, labels) {
			out = append(out, articleJSON(base, a))
		}
	}
	return ok(hcPage(ctx, "articles", path, out)), nil
}

func (s *server) ShowArticleNoLocale(ctx context.Context, request generated.ShowArticleNoLocaleRequestObject) (generated.ShowArticleNoLocaleResponseObject, error) {
	return s.article(ctx, int64(request.ArticleId))
}

func (s *server) article(ctx context.Context, id int64) (raw, error) {
	articles, err := hcRows[hcArticle](ctx, s.db, "hc_articles", "WHERE id=?", id)
	if err != nil {
		return raw{}, err
	}
	if len(articles) == 0 {
		return notFound(), nil
	}
	return ok(map[string]any{"article": articleJSON(info(ctx).base, articles[0])}), nil
}

// ArticleSearch matches the query's words against title and body (title
// weighs more); drafts are not searchable. Filters: category, section,
// label_names, created/updated before/after.
func (s *server) ArticleSearch(ctx context.Context, _ generated.ArticleSearchRequestObject) (generated.ArticleSearchResponseObject, error) {
	q := info(ctx).query
	queryText := strings.TrimSpace(q.Get("query"))
	labels := splitLabels(q.Get("label_names"))
	if queryText == "" && len(labels) == 0 && q.Get("category") == "" && q.Get("section") == "" {
		return badRequest("query, category, section or label_names is required"), nil
	}
	articles, err := hcRows[hcArticle](ctx, s.db, "hc_articles", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	sections, err := hcRows[hcSection](ctx, s.db, "hc_sections", "")
	if err != nil {
		return nil, err
	}
	categoryOf := map[int64]int64{}
	for _, sec := range sections {
		categoryOf[sec.ID] = sec.CategoryID
	}
	type hit struct {
		a     hcArticle
		score int
	}
	var hits []hit
	for _, a := range articles {
		if a.Draft || !hasLabels(a, labels) {
			continue
		}
		if c := q.Get("category"); c != "" && strconv.FormatInt(categoryOf[a.SectionID], 10) != c {
			continue
		}
		if sec := q.Get("section"); sec != "" && strconv.FormatInt(a.SectionID, 10) != sec {
			continue
		}
		if !dateWindow(q, a) {
			continue
		}
		score := 1
		if queryText != "" {
			score = 0
			plain := stripHTML(a.Body)
			for _, word := range strings.Fields(queryText) {
				term := term{value: word, phrase: false}
				title, _ := textScore(term, a.Title)
				body, _ := textScore(term, plain)
				score += 3*title + body
			}
			// Every word must appear somewhere; a phrase in quotes counts once.
			if strings.HasPrefix(queryText, `"`) && strings.HasSuffix(queryText, `"`) {
				phrase := term{value: strings.Trim(queryText, `"`), phrase: true}
				n, _ := textScore(phrase, a.Title, plain)
				score = n * 3
			} else {
				for _, word := range strings.Fields(queryText) {
					if !textMatch(term{value: word}, a.Title, plain) {
						score = 0
					}
				}
			}
		}
		if score > 0 {
			hits = append(hits, hit{a, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		switch q.Get("sort_by") {
		case "created_at":
			return hits[i].a.CreatedAt > hits[j].a.CreatedAt
		case "updated_at":
			return hits[i].a.UpdatedAt > hits[j].a.UpdatedAt
		}
		return hits[i].score > hits[j].score
	})
	base := info(ctx).base
	results := []any{}
	for _, h := range hits {
		item := articleJSON(base, h.a)
		item["result_type"] = "article"
		item["snippet"] = snippet(stripHTML(h.a.Body), queryText)
		results = append(results, item)
	}
	body := hcPage(ctx, "results", "/api/v2/help_center/articles/search", results)
	return ok(body), nil
}

func dateWindow(q url.Values, a hcArticle) bool {
	checks := []struct {
		key, value string
		before     bool
	}{
		{"created_before", a.CreatedAt, true}, {"created_after", a.CreatedAt, false},
		{"updated_before", a.UpdatedAt, true}, {"updated_after", a.UpdatedAt, false},
	}
	for _, c := range checks {
		limit := q.Get(c.key)
		if limit == "" {
			continue
		}
		day := c.value[:min(10, len(c.value))]
		if c.before && !(day < limit) || !c.before && !(day > limit) {
			return false
		}
	}
	for key, value := range map[string]string{"created_at": a.CreatedAt, "updated_at": a.UpdatedAt} {
		if want := q.Get(key); want != "" && !strings.HasPrefix(value, want) {
			return false
		}
	}
	return true
}

func splitLabels(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(strings.ToLower(part)); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// hasLabels is true when the article carries every requested label.
func hasLabels(a hcArticle, labels []string) bool {
	for _, want := range labels {
		found := false
		for _, have := range a.LabelNames {
			if strings.EqualFold(have, want) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func snippet(text, query string) string {
	lowerText := strings.ToLower(text)
	at := -1
	for _, word := range strings.Fields(strings.Trim(query, `"`)) {
		if i := strings.Index(lowerText, strings.ToLower(strings.TrimSuffix(word, "*"))); i >= 0 {
			at = i
			break
		}
	}
	if at < 0 {
		at = 0
	}
	start := max(0, at-60)
	end := min(len(text), at+140)
	return strings.TrimSpace(text[start:end])
}

func articleJSON(base string, a hcArticle) map[string]any {
	locale := a.Locale
	if locale == "" {
		locale = "en-us"
	}
	return map[string]any{
		"id": a.ID, "url": fmt.Sprintf("%s/api/v2/help_center/%s/articles/%d.json", base, locale, a.ID),
		"html_url": fmt.Sprintf("%s/hc/%s/articles/%d", base, locale, a.ID), "author_id": a.AuthorID,
		"comments_disabled": false, "draft": a.Draft, "promoted": a.Promoted, "position": a.Position,
		"vote_sum": 0, "vote_count": 0, "section_id": a.SectionID, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
		"edited_at": a.UpdatedAt, "name": a.Title, "title": a.Title, "source_locale": locale, "locale": locale,
		"outdated": false, "outdated_locales": []any{}, "permission_group_id": 1, "content_tag_ids": []any{},
		"label_names": nonNil(a.LabelNames), "user_segment_id": nil, "user_segment_ids": []any{}, "body": a.Body,
	}
}

// hcPage applies Help Center offset paging: page and per_page (default 30,
// max 100), answered with page, per_page, page_count, count and links.
func hcPage(ctx context.Context, key, path string, items []any) map[string]any {
	q := info(ctx).query
	perPage := clamp(atoi(q.Get("per_page"), 30), 1, 100)
	pageNumber := max(atoi(q.Get("page"), 1), 1)
	start := min((pageNumber-1)*perPage, len(items))
	end := min(start+perPage, len(items))
	pageCount := (len(items) + perPage - 1) / perPage
	body := map[string]any{key: items[start:end], "page": pageNumber, "per_page": perPage, "page_count": pageCount,
		"count": len(items), "sort_by": "position", "sort_order": "asc", "next_page": nil, "previous_page": nil}
	link := func(p int) string {
		values := url.Values{}
		for k, v := range q {
			values[k] = v
		}
		values.Set("page", strconv.Itoa(p))
		values.Set("per_page", strconv.Itoa(perPage))
		return info(ctx).base + path + ".json?" + values.Encode()
	}
	if end < len(items) {
		body["next_page"] = link(pageNumber + 1)
	}
	if pageNumber > 1 {
		body["previous_page"] = link(pageNumber - 1)
	}
	return body
}
