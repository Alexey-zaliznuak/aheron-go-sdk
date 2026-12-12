package integration

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/subjectevents"
)

func TestCRMOAuthSubjectEventsInstallationAndPagination(t *testing.T) {
	stamp := time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC)
	event := SubjectEvent{
		ID: crmOAuthInstallationEventID, ProjectID: crmOAuthProject, SubjectID: crmOAuthSubject,
		Title: "Subscription started", Payload: json.RawMessage(`{"count":9007199254740993}`),
		OccurredAt: stamp, CreatedAt: stamp,
	}
	integrationID := crmOAuthIntegration
	event.IntegrationID = &integrationID
	const cursor = "opaque+/=&"
	var mu sync.Mutex
	var issues, appends int
	var lastScope, token string
	client := crmOAuthFixture(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/oauth/token" {
			issues++
			token = crmOAuthIssue(t, w, r, issues)
			lastScope = r.Form.Get("scope")
			return
		}
		if r.URL.Path != "/api/crm/projects/"+crmOAuthProject+"/subjects/"+crmOAuthSubject+"/events" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("incorrect resource or credentials")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			if lastScope != "crm.write" {
				t.Errorf("unexpected append scope %q", lastScope)
			}
			appends++
			b, _ := io.ReadAll(r.Body)
			if appends == 4 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			if string(b) != `{"idempotencyKey":"source-17","title":"Subscription started","payload":{"count":9007199254740993},"occurredAt":"2026-12-10T08:30:00Z"}` {
				t.Errorf("incorrect body %s", b)
			}
			switch appends {
			case 1:
				w.WriteHeader(http.StatusUnauthorized)
				return
			case 2:
				w.WriteHeader(http.StatusCreated)
			case 3:
				w.WriteHeader(http.StatusOK)
			}
			_ = json.NewEncoder(w).Encode(event)
		case http.MethodGet:
			if lastScope != "crm.read" || r.URL.Query().Get("limit") != "10" || r.URL.Query().Get("cursor") != cursor {
				t.Error("lost list binding or cursor")
			}
			platformEvent := event
			platformEvent.IntegrationID = nil
			_ = json.NewEncoder(w).Encode(SubjectEventsPage{Events: []SubjectEvent{platformEvent}, NextCursor: "next"})
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	})
	input := AppendSubjectEventParams{IdempotencyKey: "source-17", Title: event.Title, Payload: event.Payload, OccurredAt: &stamp}
	for range 2 {
		got, err := client.AppendSubjectEvent(t.Context(), crmOAuthProject, crmOAuthSubject, input)
		if err != nil || got.ID != event.ID || got.IntegrationID == nil || *got.IntegrationID != crmOAuthIntegration || string(got.Payload) != string(event.Payload) {
			t.Fatalf("append: %#v %v", got, err)
		}
	}
	input.Title = "Different action"
	_, err := client.AppendSubjectEvent(t.Context(), crmOAuthProject, crmOAuthSubject, input)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	page, err := client.ListSubjectEvents(t.Context(), crmOAuthProject, crmOAuthSubject, ListSubjectEventsParams{Limit: 10, Cursor: cursor})
	if err != nil || len(page.Events) != 1 || page.Events[0].IntegrationID != nil || page.NextCursor != "next" {
		t.Fatalf("page: %#v %v", page, err)
	}
}

const crmOAuthInstallationEventID = "44444444-4444-4444-8444-444444444444"

func TestCRMOAuthSubjectEventInvalidRequestMakesNoNetworkCall(t *testing.T) {
	client := crmOAuthFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid request reached network")
		w.WriteHeader(http.StatusBadRequest)
	})
	for _, input := range []AppendSubjectEventParams{
		{Title: "title", IdempotencyKey: "key", Icon: "hazard"},
		{Title: "title", IdempotencyKey: "key", IconURL: "http://cdn.test/test.svg"},
		{Title: "title", IdempotencyKey: "key", Icon: subjectevents.IconMoney, IconURL: "https://cdn.test/test.svg"},
		{Title: "title"},
		{IdempotencyKey: "key"},
		{Title: "title", IdempotencyKey: "key", Payload: json.RawMessage(`[]`)},
		{Title: "title", IdempotencyKey: "key", Payload: json.RawMessage(`{`)},
	} {
		if _, err := client.AppendSubjectEvent(t.Context(), crmOAuthProject, crmOAuthSubject, input); err == nil {
			t.Error("invalid event accepted")
		}
	}
	for _, id := range []string{"", crmOAuthSubject + "/events"} {
		if _, err := client.ListSubjectEvents(t.Context(), crmOAuthProject, id, ListSubjectEventsParams{}); err == nil {
			t.Error("bad id accepted")
		}
	}
	if _, err := client.ListSubjectEvents(t.Context(), crmOAuthProject, crmOAuthSubject, ListSubjectEventsParams{Limit: 101}); err == nil {
		t.Error("bad limit accepted")
	}
	for _, invalid := range []*CRMClient{{}, {user: &crmUser{}}} {
		if _, err := invalid.AppendSubjectEvent(t.Context(), crmOAuthProject, crmOAuthSubject, AppendSubjectEventParams{Title: "title", IdempotencyKey: "key"}); err == nil {
			t.Error("unattributed write accepted")
		}
	}
}

func TestProjectKeyEventIcons(t *testing.T) {
	icons := map[subjectevents.Icon]string{}
	for _, name := range subjectevents.Icons() {
		icons[name] = "https://static.example.org/" + string(name) + ".svg"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && r.URL.Path == "/api/crm/subject-event-icons" {
			if r.Header.Get("Authorization") != "" {
				t.Error("credential sent to public endpoint")
			}
			_ = json.NewEncoder(w).Encode(icons)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/api/crm/projects/"+crmOAuthProject+"/subjects/"+crmOAuthSubject+"/events" || r.Header.Get("Authorization") != "Bearer project-key" {
			t.Error("unexpected append request")
		}
		var input AppendSubjectEventParams
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		url := input.IconURL
		if input.Icon != "" {
			url = icons[input.Icon]
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(SubjectEvent{ID: crmOAuthInstallationEventID, ProjectID: crmOAuthProject, SubjectID: crmOAuthSubject, Source: "project", Icon: input.Icon, IconURL: url})
	}))
	defer srv.Close()
	client, err := New(Config{APIKey: "project-key", CRMURL: srv.URL + "/api/crm"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.CRM.ListSubjectEventIcons(t.Context())
	if err != nil || got[subjectevents.IconMoney] != icons[subjectevents.IconMoney] {
		t.Fatal(got, err)
	}
	for _, in := range []AppendSubjectEventParams{
		{Title: "Paid", IdempotencyKey: "a", Icon: subjectevents.IconMoney},
		{Title: "Note", IdempotencyKey: "b", IconURL: "https://cdn.test/note.png"},
	} {
		e, err := client.CRM.AppendSubjectEvent(t.Context(), crmOAuthProject, crmOAuthSubject, in)
		if err != nil || e.Source != "project" || e.Icon != in.Icon || e.IconURL != in.IconURL+icons[in.Icon] {
			t.Fatal(e, err)
		}
	}
}
