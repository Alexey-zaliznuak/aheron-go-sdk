package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/integrationoauth"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAgentRuns(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if r.FormValue("audience") != "ai-agents" || r.FormValue("scope") != "ai.generate" || r.FormValue("installationId") != filesOAuthInstall {
				t.Error("wrong token binding")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"access_token":"aho_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","token_type":"Bearer","expires_in":300,"scope":"ai.generate"}`)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer aho_") {
			t.Error("missing access token")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/agents/v1/groups":
			io.WriteString(w, `{"items":[{"id":"`+filesOAuthFile+`","name":"support"}]}`)
		case "POST /api/agents/v1/runs":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"requestId":"`+filesOAuthProject+`"`) {
				t.Error("wrong request")
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			io.WriteString(w, `{"runId":"`+filesOAuthProject+`","status":"queued"}`)
		case "GET /api/agents/v1/runs/" + filesOAuthProject:
			io.WriteString(w, `{"runId":"`+filesOAuthProject+`","status":"completed","result":{"messages":[{"text":"ok"}]}}`)
		default:
			io.WriteString(w, `{"runId":"`+filesOAuthProject+`","status":"running"}`)
		}
	}))
	defer server.Close()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	provider, err := integrationoauth.NewProvider(integrationoauth.Config{ClientID: filesOAuthInstall, KeyID: "key", PrivateKey: key, TokenEndpoint: server.URL + "/oauth/token", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewAgentClient(server.URL+"/api/agents/v1", provider, filesOAuthProject, filesOAuthInstall, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	groups, err := c.Groups(ctx)
	if err != nil || len(groups) != 1 {
		t.Fatal(err)
	}
	run, err := c.Start(ctx, AgentRunInput{GroupID: groups[0].ID, RequestID: filesOAuthProject, Messages: []AgentMessage{{Role: "user", Text: "hi"}}})
	if err != nil || run.Status != "queued" {
		t.Fatal(err)
	}
	run, err = c.Get(ctx, run.RunID)
	if err != nil || run.Result.Messages[0].Text != "ok" {
		t.Fatal(err)
	}
	if _, err = c.Get(ctx, filesOAuthFile); err == nil {
		t.Fatal("accepted wrong run")
	}
}
func TestAgentWakeContract(t *testing.T) {
	w := &AgentWake{RequestID: filesOAuthFile, At: time.Now()}
	for _, result := range []AgentResult{
		{Wake: w}, {Wake: w, Messages: []AgentReply{{Text: "ok"}}}, {Silent: true},
	} {
		if !result.validOutcome(filesOAuthProject) {
			t.Fatal(result)
		}
	}
	for _, result := range []AgentResult{
		{}, {Silent: true, Wake: w}, {Silent: true, Messages: []AgentReply{{Text: "ok"}}},
		{Wake: &AgentWake{RequestID: filesOAuthFile}}, {Wake: w, Finish: &AgentFinish{Output: "done", Parameters: map[string]json.RawMessage{}}},
	} {
		if result.validOutcome(filesOAuthProject) {
			t.Fatal(result)
		}
	}
	r := &AgentResume{RunID: filesOAuthProject, Trigger: "timer"}
	if !r.Valid(true, filesOAuthInstall, filesOAuthFile) || r.Valid(false, filesOAuthInstall, filesOAuthFile) || r.Valid(true, "", filesOAuthFile) || r.Valid(true, filesOAuthInstall, filesOAuthProject) {
		t.Fatal("invalid timer authorization")
	}
	r.Trigger = "message"
	if !r.Valid(true, filesOAuthInstall, filesOAuthFile) {
		t.Fatal("interruption rejected")
	}
	r.Trigger = "other"
	if r.Valid(true, filesOAuthInstall, filesOAuthFile) {
		t.Fatal("unknown wake cause accepted")
	}
}
func TestFilesOAuthCopy(t *testing.T) {
	c := filesOAuthFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			filesOAuthIssue(t, w, r, 1, "files.write")
			return
		}
		if r.Method != "POST" || r.URL.Path != "/api/media/files/"+filesOAuthFile+"/copy" {
			t.Error("wrong route")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		io.WriteString(w, `{"id":"`+filesOAuthInstall+`","namespace":"inbox"}`)
	}, nil)
	if _, err := c.CopyToNamespace(context.Background(), filesOAuthFile, "inbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CopyToNamespace(context.Background(), filesOAuthFile, "other"); err == nil {
		t.Fatal("wrong namespace")
	}
}
