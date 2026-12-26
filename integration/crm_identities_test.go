package integration

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnsureIdentityResponseOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/p/subjects/ensure-identities" || r.Method != "POST" {
			t.Errorf("unexpected route %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"key":"wrong","subjectId":"s"}]`)
	}))
	defer server.Close()
	c, err := New(Config{CRMURL: server.URL, APIKey: "project-key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.CRM.EnsureSubjectIdentities(context.Background(), "p", IdentityBatch{Items: []IdentityItem{{Key: "expected"}}}); err == nil {
		t.Fatal("mismatched result accepted")
	}
}
