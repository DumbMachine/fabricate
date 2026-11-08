package googlecalendar

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/resources/googlecalendar/generated"
)

func TestEventListQuerySemantics(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{})
	list := func(rawQuery string) []string {
		t.Helper()
		response := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?"+rawQuery, "", testToken)
		if response.Code != http.StatusOK {
			t.Fatalf("list %s = %d %s", rawQuery, response.Code, response.Body.String())
		}
		page := decodeJSON[generated.Events](t, response)
		if page.Items == nil {
			t.Fatalf("list %s missing items: %s", rawQuery, response.Body.String())
		}
		ids := make([]string, 0, len(*page.Items))
		for _, item := range *page.Items {
			ids = append(ids, *item.Id)
		}
		return ids
	}
	equal := func(got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v want %v", got, want)
			}
		}
	}
	equal(list("singleEvents=true"), []string{sprintID, offsiteID})
	equal(list(""), []string{sprintID, offsiteID})
	equal(list("showDeleted=true"), []string{sprintID, offsiteID, vendorID})
	equal(list("orderBy=updated&singleEvents=true&showDeleted=true"), []string{offsiteID, vendorID, sprintID})
	equal(list("orderBy=startTime&singleEvents=true&showDeleted=true"), []string{vendorID, sprintID, offsiteID})
	equal(list("updatedMin=2026-02-11T12:00:00.000Z&orderBy=updated&showDeleted=false"), []string{vendorID, sprintID})
	equal(list("updatedMin=2026-02-11T12:00:00.001Z&orderBy=updated"), []string{sprintID})
	equal(list("timeMin="+url.QueryEscape("2026-03-02T17:59:59Z")), []string{sprintID, offsiteID})
	equal(list("timeMin="+url.QueryEscape("2026-03-02T18:00:00Z")), []string{offsiteID})
	equal(list("timeMin="+url.QueryEscape("2026-03-02T18:00:00.999Z")), []string{offsiteID})
	equal(list("timeMax="+url.QueryEscape("2026-03-02T17:00:01Z")+"&orderBy=startTime&singleEvents=true"), []string{sprintID})
	equal(list("timeMax="+url.QueryEscape("2026-03-02T17:00:00Z")), nil)
	equal(list("q="+url.QueryEscape("war room")), []string{sprintID})
	equal(list("q="+url.QueryEscape(`"war room"`)), []string{sprintID})
	equal(list("q="+url.QueryEscape("hq missing")), nil)
	equal(list("iCalUID="+url.QueryEscape(sprintID+"@google.com")), []string{sprintID})
	equal(list("maxResults=5000"), []string{sprintID, offsiteID})

	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	offsiteStart := time.Date(2026, 4, 16, 0, 0, 0, 0, zone).UTC().Format(time.RFC3339)
	offsiteEnd := time.Date(2026, 4, 18, 0, 0, 0, 0, zone).UTC().Format(time.RFC3339)
	equal(list("timeMin="+url.QueryEscape(offsiteStart)+"&timeMax="+url.QueryEscape(offsiteEnd)), []string{offsiteID})
	equal(list("timeMax="+url.QueryEscape(offsiteStart)), []string{sprintID})
	equal(list("timeMin="+url.QueryEscape(offsiteEnd)), nil)

	badOrder := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?orderBy=startTime", "", testToken)
	if badOrder.Code != http.StatusBadRequest || !strings.Contains(badOrder.Body.String(), "The requested ordering is not available for the particular query.") {
		t.Fatalf("startTime without singleEvents = %d %s", badOrder.Code, badOrder.Body.String())
	}
	emptyRange := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?timeMin="+url.QueryEscape("2026-03-03T00:00:00Z")+"&timeMax="+url.QueryEscape("2026-03-02T00:00:00Z"), "", testToken)
	if emptyRange.Code != http.StatusBadRequest || !strings.Contains(emptyRange.Body.String(), "timeMax must be greater than timeMin.") {
		t.Fatalf("time range = %d %s", emptyRange.Code, emptyRange.Body.String())
	}
	tooSmall := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?maxResults=0", "", testToken)
	if tooSmall.Code != http.StatusBadRequest || !strings.Contains(tooSmall.Body.String(), "maxResults") {
		t.Fatalf("maxResults 0 = %d %s", tooSmall.Code, tooSmall.Body.String())
	}

	first := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?maxResults=1&orderBy=updated&singleEvents=true", "", testToken)
	firstPage := decodeJSON[generated.Events](t, first)
	if first.Code != http.StatusOK || firstPage.NextPageToken == nil || len(*firstPage.Items) != 1 || *(*firstPage.Items)[0].Id != offsiteID {
		t.Fatalf("page 1 = %d %s", first.Code, first.Body.String())
	}
	second := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?maxResults=1&orderBy=updated&singleEvents=true&pageToken="+url.QueryEscape(*firstPage.NextPageToken), "", testToken)
	secondPage := decodeJSON[generated.Events](t, second)
	if second.Code != http.StatusOK || secondPage.NextPageToken != nil || len(*secondPage.Items) != 1 || *(*secondPage.Items)[0].Id != sprintID {
		t.Fatalf("page 2 = %d %s", second.Code, second.Body.String())
	}
	reused := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events?maxResults=1&orderBy=startTime&singleEvents=true&pageToken="+url.QueryEscape(*firstPage.NextPageToken), "", testToken)
	if reused.Code != http.StatusBadRequest || !strings.Contains(reused.Body.String(), "Invalid page token value.") {
		t.Fatalf("reused token = %d %s", reused.Code, reused.Body.String())
	}
}

func TestTextQueryMatchesOrganizerAndDescription(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{})
	response := request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+callsID+"/events?q="+url.QueryEscape("northwind INV-4812"), "", testToken)
	page := decodeJSON[generated.Events](t, response)
	if response.Code != http.StatusOK || page.Items == nil || len(*page.Items) != 1 || *(*page.Items)[0].Summary != "Northwind renewal call" {
		t.Fatalf("q = %d %s", response.Code, response.Body.String())
	}
	organizer := request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+callsID+"/events?q="+url.QueryEscape("customer calls"), "", testToken)
	found := decodeJSON[generated.Events](t, organizer)
	if organizer.Code != http.StatusOK || found.Items == nil || len(*found.Items) != 2 {
		t.Fatalf("organizer q = %d %s", organizer.Code, organizer.Body.String())
	}
}

func TestClampLimit(t *testing.T) {
	got, err := clampLimit(nil, eventPageDefault, eventPageMax)
	if err != nil || got != 250 {
		t.Fatalf("default = %d %v", got, err)
	}
	huge := 9000
	got, err = clampLimit(&huge, eventPageDefault, eventPageMax)
	if err != nil || got != 2500 {
		t.Fatalf("clamp = %d %v", got, err)
	}
	zero := 0
	if _, err = clampLimit(&zero, listPageDefault, listPageMax); err == nil {
		t.Fatal("expected maxResults 0 to fail")
	}
}
