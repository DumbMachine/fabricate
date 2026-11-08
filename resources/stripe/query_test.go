package stripe

import (
	"net/url"
	"testing"
	"time"
)

func TestParseListQueryRejectsLimitTypeAndCursorConflicts(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	boundary := now.Add(-eventWindow).Unix()
	if !eventVisible(boundary, now) || eventVisible(boundary-1, now) {
		t.Fatalf("30-day window boundary = %d", boundary)
	}
	cases := []struct {
		raw    string
		kind   listKind
		status int
		param  string
	}{
		{"limit=0", kindEvents, 400, "limit"},
		{"limit=101", kindCustomers, 400, "limit"},
		{"limit=foo", kindProducts, 400, "limit"},
		{"created=1&created[gte]=1", kindEvents, 400, "created"},
		{"starting_after=evt_a&ending_before=evt_b", kindEvents, 400, "starting_after"},
		{"type=customer.created&types[]=customer.created", kindEvents, 400, "type"},
		{"email=" + string(make([]byte, 513)), kindCustomers, 400, "email"},
		{"expand[]=data", kindEvents, 400, "expand"},
		{"active=not-a-bool", kindProducts, 400, "active"},
	}
	for _, tc := range cases {
		values, err := url.ParseQuery(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		_, failure := parseListQuery(values, tc.kind)
		if failure == nil || failure.status != tc.status {
			t.Fatalf("%s: got %#v", tc.raw, failure)
		}
		if tc.param != "" && (failure.body.Error.Param == nil || *failure.body.Error.Param != tc.param) {
			t.Fatalf("%s param = %v, want %s", tc.raw, failure.body.Error.Param, tc.param)
		}
	}
	ok, failure := parseListQuery(url.Values{"limit": {"10"}, "created[gte]": {"1791547200"}, "type": {"customer.*"}}, kindEvents)
	if failure != nil || ok.limit != 10 || ok.gte == nil || *ok.gte != 1791547200 || ok.eventType == nil || *ok.eventType != "customer.*" {
		t.Fatalf("feed query = %+v failure=%v", ok, failure)
	}
	many := url.Values{}
	for i := 0; i < 21; i++ {
		many.Add("types[]", "customer.created")
	}
	if _, failure := parseListQuery(many, kindEvents); failure == nil {
		t.Fatal("21 types accepted")
	}
}

func TestTypeFilterAndPagination(t *testing.T) {
	if !typeMatches("customer.*", "customer.created") || typeMatches("customer.*", "product.created") || !typeMatches("customer.created", "customer.created") {
		t.Fatal("wildcard type match")
	}
	rows := []timedRow{
		{ID: "new", Created: 30, Seq: 3},
		{ID: "mid", Created: 20, Seq: 2},
		{ID: "old", Created: 10, Seq: 1},
	}
	page, more := paginate(rows, listQuery{limit: 1, startingAfter: "new"}, rows[0])
	if more != true || len(page) != 1 || page[0].ID != "mid" {
		t.Fatalf("starting_after page = %+v more=%v", page, more)
	}
	page, more = paginate(rows, listQuery{limit: 1, endingBefore: "old"}, rows[2])
	if more != true || len(page) != 1 || page[0].ID != "mid" {
		t.Fatalf("ending_before page = %+v more=%v", page, more)
	}
	same := []timedRow{{ID: "later", Created: 10, Seq: 2}, {ID: "earlier", Created: 10, Seq: 1}}
	page, more = paginate(same, listQuery{limit: 1, startingAfter: "later"}, same[0])
	if more || len(page) != 1 || page[0].ID != "earlier" {
		t.Fatalf("same-second page = %+v more=%v", page, more)
	}
	if !createdMatch(10, listQuery{createdExact: int64ptr(10), gte: nil}) || createdMatch(9, listQuery{gte: int64ptr(10)}) {
		t.Fatal("created filter")
	}
}

func int64ptr(v int64) *int64 { return &v }
