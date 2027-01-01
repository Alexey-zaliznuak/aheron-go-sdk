package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/integrationoauth"
)

// AgentClient uses an installation token for the ai-agents audience.
// Set BaseURL to the trusted service prefix ending in /api/agents/v1.
type AgentClient struct {
	base string
	auth *integrationoauth.Client
}

func NewAgentClient(base string, provider *integrationoauth.Provider, projectID, installationID string, client *http.Client) (*AgentClient, error) {
	base = strings.TrimRight(base, "/")
	auth, err := integrationoauth.NewClient(integrationoauth.ClientConfig{BaseURL: base, Provider: provider, HTTPClient: client, TokenRequest: integrationoauth.Request{ProjectID: projectID, InstallationID: installationID, Audience: "ai-agents", Scopes: []string{"ai.generate"}}})
	if err != nil {
		return nil, err
	}
	return &AgentClient{base: base, auth: auth}, nil
}

type AgentGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type AgentMessage struct {
	Role    string   `json:"role"`
	Text    string   `json:"text,omitempty"`
	FileIDs []string `json:"fileIds,omitempty"`
}
type AgentRunInput struct {
	AllowWake         bool              `json:"allowWake,omitempty"`
	Resume            *AgentResume      `json:"resume,omitempty"`
	Instruction       string            `json:"instruction,omitempty"`
	InstructionValues map[string]string `json:"instructionValues,omitempty"`
	Exits             []AgentExit       `json:"exits,omitempty"`
	GroupID           string            `json:"groupId"`
	ConversationID    string            `json:"conversationId,omitempty"`
	RequestID         string            `json:"requestId"`
	Messages          []AgentMessage    `json:"messages"`
}

// AgentResume references the previous completed run in the same conversation.
// The caller consumes its wake exactly once, either on time or on new input.
type AgentResume struct {
	RunID   string `json:"runId"`
	Trigger string `json:"trigger"` // timer or message
}

func (r *AgentResume) Valid(allow bool, conversationID, requestID string) bool {
	if !allow {
		return r == nil
	}
	if !integrationOAuthUUID(conversationID) {
		return false
	}
	return r == nil || (integrationOAuthUUID(r.RunID) && r.RunID != requestID && (r.Trigger == "timer" || r.Trigger == "message"))
}

// AgentWake schedules one continuation. Use RequestID for the timer run only.
// Do not reconstruct the provider request from the conversation.
type AgentWake struct {
	RequestID string    `json:"requestId"`
	At        time.Time `json:"at"`
}

type AgentReply struct {
	Text    string   `json:"text,omitempty"`
	FileIDs []string `json:"fileIds,omitempty"`
}
type AgentResult struct {
	Wake     *AgentWake   `json:"wake,omitempty"`
	Silent   bool         `json:"silent,omitempty"`
	Messages []AgentReply `json:"messages"`
	Finish   *AgentFinish `json:"finish,omitempty"`
}
type AgentRun struct {
	RunID     string       `json:"runId"`
	Status    string       `json:"status"`
	Result    *AgentResult `json:"result,omitempty"`
	ErrorCode string       `json:"errorCode,omitempty"`
}

var errAgentResponse = errors.New("integration: invalid agent response")

func (c *AgentClient) do(ctx context.Context, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return integrationoauth.ErrRequest
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.auth.DoIdempotent(ctx, req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && !(method == "POST" && res.StatusCode == 201) {
		return &APIError{Method: method, URL: "/agents", Status: res.StatusCode, Message: "agent request rejected"}
	}
	const maxSize = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
	if err != nil || len(data) > maxSize || json.Unmarshal(data, out) != nil {
		return errAgentResponse
	}
	return nil
}
func (c *AgentClient) Groups(ctx context.Context) ([]AgentGroup, error) {
	var out struct {
		Items []AgentGroup `json:"items"`
	}
	if err := c.do(ctx, "GET", "/groups", nil, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		return nil, errAgentResponse
	}
	for _, g := range out.Items {
		if !integrationOAuthUUID(g.ID) || g.Name == "" {
			return nil, errAgentResponse
		}
	}
	return out.Items, nil
}

// Start reuses requestId as runId. Retry only with identical input.
func (c *AgentClient) Start(ctx context.Context, in AgentRunInput) (AgentRun, error) {
	if !in.Resume.Valid(in.AllowWake, in.ConversationID, in.RequestID) {
		return AgentRun{}, integrationoauth.ErrRequest
	}
	if ValidateAgentExits(in.Exits) != nil || len(in.InstructionValues) > 0 && strings.TrimSpace(in.Instruction) == "" {
		return AgentRun{}, integrationoauth.ErrRequest
	}
	if !integrationOAuthUUID(in.GroupID) || !integrationOAuthUUID(in.RequestID) || in.ConversationID != "" && !integrationOAuthUUID(in.ConversationID) || len(in.Messages) == 0 {
		return AgentRun{}, integrationoauth.ErrRequest
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return AgentRun{}, err
	}
	return c.run(ctx, "POST", "/runs", in.RequestID, raw)
}
func (c *AgentClient) Get(ctx context.Context, id string) (AgentRun, error) {
	if !integrationOAuthUUID(id) {
		return AgentRun{}, integrationoauth.ErrRequest
	}
	return c.run(ctx, "GET", "/runs/"+id, id, nil)
}
func (c *AgentClient) run(ctx context.Context, method, path, id string, body []byte) (AgentRun, error) {
	var out AgentRun
	if err := c.do(ctx, method, path, body, &out); err != nil {
		return AgentRun{}, err
	}
	if out.RunID != id {
		return AgentRun{}, errAgentResponse
	}
	switch out.Status {
	case "queued", "running", "failed":
		if out.Result != nil {
			return AgentRun{}, errAgentResponse
		}
	case "completed":
		if !out.Result.validOutcome(id) {
			return AgentRun{}, errAgentResponse
		}
		for _, m := range out.Result.Messages {
			if strings.TrimSpace(m.Text) == "" && len(m.FileIDs) == 0 {
				return AgentRun{}, errAgentResponse
			}
			for _, id := range m.FileIDs {
				if !integrationOAuthUUID(id) {
					return AgentRun{}, errAgentResponse
				}
			}
		}
	default:
		return AgentRun{}, errAgentResponse
	}
	return out, nil
}

func (r *AgentResult) validOutcome(id string) bool {
	if r == nil {
		return false
	}
	if f := r.Finish; f != nil {
		return agentIdentifier.MatchString(f.Output) && f.Parameters != nil && len(r.Messages) == 0 && r.Wake == nil && !r.Silent
	}
	if r.Silent {
		return len(r.Messages) == 0 && r.Wake == nil
	}
	if w := r.Wake; w != nil {
		return integrationOAuthUUID(w.RequestID) && w.RequestID != id && !w.At.IsZero()
	}
	return len(r.Messages) > 0
}
