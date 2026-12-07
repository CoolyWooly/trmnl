package jira

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearch(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me@example.com" || p != "tok" {
			w.Header().Set("X-Seraph-LoginReason", "AUTHENTICATED_FAILED")
			w.Write([]byte(`{"issues":[]}`)) // what Jira Cloud does: an anonymous empty result
			return
		}
		if r.URL.Path != "/rest/api/3/search/jql" || r.URL.Query().Get("jql") != "assignee = currentUser()" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"errorMessages":["bad jql"]}`))
			return
		}
		w.Write([]byte(`{"issues":[
			{"key":"LP-1","fields":{"summary":"todo","status":{"statusCategory":{"key":"new"}}}},
			{"key":"LP-2","fields":{"summary":"doing","status":{"statusCategory":{"key":"indeterminate"}}}},
			{"key":"LP-3","fields":{"summary":"todo too","status":{"statusCategory":{"key":"new"}}}}]}`))
	}))
	defer srv.Close()
	ctx := context.Background()

	got, err := search(ctx, srv.Client(), srv.URL+"/", "me@example.com", "tok", "assignee = currentUser()")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Key != "LP-2" || !got[0].InProgress || got[1].Key != "LP-1" || got[2].Key != "LP-3" {
		t.Fatalf("got %+v", got)
	}

	if _, err := search(ctx, srv.Client(), srv.URL, "me@example.com", "tok", "x"); err == nil || err.Error() != "jira: HTTP 400: bad jql" {
		t.Fatalf("bad jql: %v", err)
	}
	if _, err := search(ctx, srv.Client(), srv.URL, "me@example.com", "wrong", "x"); !errors.Is(err, ErrAuth) {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := search(ctx, srv.Client(), "http://example.com", "me@example.com", "tok", "x"); err == nil {
		t.Fatal("plain http must be refused")
	}
}
