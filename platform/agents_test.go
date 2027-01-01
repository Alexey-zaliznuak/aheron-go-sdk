package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAgentConsoleRoutes(t *testing.T) {
	var count atomic.Int32
	prefix := "/api/projects/" + projectID + "/ai-"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+testToken("manager") {
			t.Error("wrong principal")
		}
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, prefix) {
		case "GET connections":
			_, _ = w.Write([]byte(`{"items":[{"name":"provider","apiKey":"private"}]}`))
			return
		case "GET models":
			if r.URL.Query().Get("q") != "x/y + &" {
				t.Error("query")
			}
		case "PUT model-settings/" + otherID:
			if body["revision"] != float64(3) || body["temperature"] != float64(0) {
				t.Error("setting")
			}
		case "GET mcp-connections/integration:" + schemeID + "/tools":
		case "DELETE agent-groups/" + schemeID:
			if r.URL.Query().Get("revision") != "7" {
				t.Error("group revision")
			}
			w.WriteHeader(204)
			return
		case "POST agent-groups/" + schemeID + "/memory":
			if body["op"] != "patch" || body["payloadJson"] != `{"n":9007199254740993}` {
				t.Error("memory")
			}
		case "POST agent-chats/" + schemeID + "/messages":
			if body["requestId"] != otherID || body["seq"] != float64(5) {
				t.Error("chat input")
			}
			w.WriteHeader(409)
			return
		case "POST agent-runs":
			w.WriteHeader(503)
			_, _ = w.Write([]byte("private"))
			return
		default:
			t.Error(r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	c, e := New(Config{BaseURL: server.URL + "/api", TokenProvider: provider(t, testToken("first")), AllowLoopbackHTTP: true})
	if e != nil {
		t.Fatal(e)
	}
	c, e = c.WithTokenProvider(provider(t, testToken("manager")))
	if e != nil {
		t.Fatal(e)
	}
	a, ctx := c.Agents, context.Background()
	con, e := a.Connections(ctx, projectID)
	b, _ := json.Marshal(con)
	if e != nil || len(con.Items) != 1 || strings.Contains(string(b), "private") {
		t.Fatal("connection projection", e)
	}
	if _, e = a.SearchModels(ctx, projectID, "x/y + &"); e != nil {
		t.Fatal(e)
	}
	zero := 0.0
	if _, e = a.UpdateModelSetting(ctx, projectID, otherID, 3, AIModelOptions{Temperature: &zero}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.MCPTools(ctx, projectID, "integration:"+schemeID); e != nil {
		t.Fatal(e)
	}
	if e = a.DeleteGroup(ctx, projectID, schemeID, 7); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Memory(ctx, projectID, schemeID, AgentMemoryRequest{Op: "patch", Key: "k", Revision: otherID, PayloadJSON: `{"n":9007199254740993}`}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.SendChatMessage(ctx, projectID, schemeID, AgentChatInput{RequestID: otherID, Seq: 5}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e = a.StartRun(ctx, projectID, AgentRunInput{RequestID: otherID, GroupID: schemeID}); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal(e)
	}
	if _, e = a.MCPTools(ctx, projectID, "external:../other"); !errors.Is(e, ErrInvalidInput) {
		t.Fatal(e)
	}
	if e = a.DeleteMCPConnection(ctx, projectID, "integration:"+schemeID, 1); !errors.Is(e, ErrInvalidInput) {
		t.Fatal(e)
	}
	if _, e = a.Chat(ctx, "../", schemeID); !errors.Is(e, ErrInvalidInput) {
		t.Fatal(e)
	}
	if _, e = a.Memory(ctx, projectID, schemeID, AgentMemoryRequest{Op: "delete", Key: "key"}); !errors.Is(e, ErrInvalidInput) {
		t.Fatal(e)
	}
	if count.Load() != 8 {
		t.Fatalf("unexpected requests: %d", count.Load())
	}
}
