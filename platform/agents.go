package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// AgentsClient uses the project manager API with the caller's user credentials.
// Secrets and OAuth exchanges are intentionally absent from these projections.
type AgentsClient struct{ client *Client }

type AgentItems[T any] struct {
	Items []T `json:"items"`
}

type AIConnection struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"`
	CreatedAt time.Time `json:"createdAt"`
}
type AIConnections struct {
	Items               []AIConnection `json:"items"`
	OpenRouterAvailable bool           `json:"openRouterAvailable"`
}
type AIModel struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	SupportsTemperature bool     `json:"supportsTemperature"`
	ReasoningOptions    []string `json:"reasoningOptions"`
}
type AIModelOptions struct {
	Name         string   `json:"name"`
	ConnectionID string   `json:"connectionId"`
	ModelID      string   `json:"modelId"`
	Reasoning    string   `json:"reasoning,omitempty"`
	Temperature  *float64 `json:"temperature,omitempty"`
}
type AgentResource struct {
	ID        string    `json:"id"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type AIModelSetting struct {
	AgentResource
	AIModelOptions
}
type AgentGroupOptions struct {
	Name                   string   `json:"name"`
	ModelSettingID         string   `json:"modelSettingId"`
	SystemPrompt           string   `json:"systemPrompt"`
	ConversationMemory     bool     `json:"conversationMemory"`
	GroupMemory            bool     `json:"groupMemory"`
	AheronMCP              bool     `json:"aheronMcp"`
	MCPConnectionIDs       []string `json:"mcpConnectionIds"`
	CallModel              bool     `json:"callModel"`
	AllowedModelSettingIDs []string `json:"allowedModelSettingIds"`
}
type AgentGroup struct {
	AgentResource
	AgentGroupOptions
}
type AgentMCPConnection struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint,omitempty"`
	HasToken    bool   `json:"hasToken"`
	OAuthStatus string `json:"oauthStatus,omitempty"`
	Revision    int64  `json:"revision"`
}
type AgentMCPOptions struct {
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	OAuth      bool   `json:"oauth"`
	ClearToken bool   `json:"clearToken,omitempty"`
}
type AgentMCPTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	ReadOnly    bool            `json:"readOnly"`
	Destructive bool            `json:"destructive"`
	Idempotent  bool            `json:"idempotent"`
}

func agentID(id string) bool {
	return resourceID.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}
func agentRef(ref string, externalOnly bool) bool {
	kind, id, ok := strings.Cut(ref, ":")
	return ok && (kind == "external" || (!externalOnly && kind == "integration")) && agentID(id)
}

// Paths are built only by the typed operations below. All dynamic segments are
// validated before the transport is allowed to acquire a credential.
func (a *AgentsClient) request(ctx context.Context, p, method, path string, query url.Values, body, out any) error {
	if !agentID(p) {
		return ErrInvalidInput
	}
	return a.client.requestJSON(ctx, "project agents", method, "/projects/"+p+"/ai-"+path, query, body, out)
}
func agentRead[T any](ctx context.Context, a *AgentsClient, p, path string, q url.Values) (T, error) {
	var out T
	err := a.request(ctx, p, "GET", path, q, nil, &out)
	return out, err
}
func (a *AgentsClient) remove(ctx context.Context, p, collection, id string, revision int64) error {
	if revision < 1 || (collection == "mcp-connections" && !agentRef(id, true)) || (collection != "mcp-connections" && !agentID(id)) {
		return ErrInvalidInput
	}
	return a.request(ctx, p, "DELETE", collection+"/"+id, url.Values{"revision": {strconv.FormatInt(revision, 10)}}, nil, nil)
}

func (a *AgentsClient) Connections(ctx context.Context, p string) (AIConnections, error) {
	return agentRead[AIConnections](ctx, a, p, "connections", nil)
}
func (a *AgentsClient) CreateAheronConnection(ctx context.Context, p, name string) (AIConnection, error) {
	var out AIConnection
	err := a.request(ctx, p, "POST", "connections", nil, map[string]string{"name": name, "provider": "aheron"}, &out)
	return out, err
}
func (a *AgentsClient) DeleteConnection(ctx context.Context, p, id string) error {
	if !agentID(id) {
		return ErrInvalidInput
	}
	return a.request(ctx, p, "DELETE", "connections/"+id, nil, nil, nil)
}
func (a *AgentsClient) SearchModels(ctx context.Context, p, q string) (AgentItems[AIModel], error) {
	return agentRead[AgentItems[AIModel]](ctx, a, p, "models", url.Values{"q": {q}})
}
func (a *AgentsClient) ModelSettings(ctx context.Context, p string) (AgentItems[AIModelSetting], error) {
	return agentRead[AgentItems[AIModelSetting]](ctx, a, p, "model-settings", nil)
}
func (a *AgentsClient) CreateModelSetting(ctx context.Context, p string, in AIModelOptions) (AIModelSetting, error) {
	var out AIModelSetting
	err := a.request(ctx, p, "POST", "model-settings", nil, in, &out)
	return out, err
}
func (a *AgentsClient) UpdateModelSetting(ctx context.Context, p, id string, revision int64, in AIModelOptions) (AIModelSetting, error) {
	var out AIModelSetting
	if !agentID(id) || revision < 1 {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "PUT", "model-settings/"+id, nil, struct {
		AIModelOptions
		Revision int64 `json:"revision"`
	}{in, revision}, &out)
	return out, err
}
func (a *AgentsClient) DeleteModelSetting(ctx context.Context, p, id string, revision int64) error {
	return a.remove(ctx, p, "model-settings", id, revision)
}
func (a *AgentsClient) Groups(ctx context.Context, p string) (AgentItems[AgentGroup], error) {
	return agentRead[AgentItems[AgentGroup]](ctx, a, p, "agent-groups", nil)
}
func (a *AgentsClient) CreateGroup(ctx context.Context, p string, in AgentGroupOptions) (AgentGroup, error) {
	var out AgentGroup
	err := a.request(ctx, p, "POST", "agent-groups", nil, in, &out)
	return out, err
}
func (a *AgentsClient) UpdateGroup(ctx context.Context, p, id string, revision int64, in AgentGroupOptions) (AgentGroup, error) {
	var out AgentGroup
	if !agentID(id) || revision < 1 {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "PUT", "agent-groups/"+id, nil, struct {
		AgentGroupOptions
		Revision int64 `json:"revision"`
	}{in, revision}, &out)
	return out, err
}
func (a *AgentsClient) DeleteGroup(ctx context.Context, p, id string, revision int64) error {
	return a.remove(ctx, p, "agent-groups", id, revision)
}
func (a *AgentsClient) MCPConnections(ctx context.Context, p string) (AgentItems[AgentMCPConnection], error) {
	return agentRead[AgentItems[AgentMCPConnection]](ctx, a, p, "mcp-connections", nil)
}

// MCPTools contacts the selected provider and can refresh its authorization.
func (a *AgentsClient) MCPTools(ctx context.Context, p, ref string) (AgentItems[AgentMCPTool], error) {
	if !agentRef(ref, false) {
		return AgentItems[AgentMCPTool]{}, ErrInvalidInput
	}
	return agentRead[AgentItems[AgentMCPTool]](ctx, a, p, "mcp-connections/"+ref+"/tools", nil)
}
func (a *AgentsClient) CreateMCPConnection(ctx context.Context, p string, in AgentMCPOptions) (AgentMCPConnection, error) {
	var out AgentMCPConnection
	if in.ClearToken {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "POST", "mcp-connections", nil, in, &out)
	return out, err
}
func (a *AgentsClient) UpdateMCPConnection(ctx context.Context, p, ref string, revision int64, in AgentMCPOptions) (AgentMCPConnection, error) {
	var out AgentMCPConnection
	if !agentRef(ref, true) || revision < 1 {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "PUT", "mcp-connections/"+ref, nil, struct {
		AgentMCPOptions
		Revision int64 `json:"revision"`
	}{in, revision}, &out)
	return out, err
}
func (a *AgentsClient) DeleteMCPConnection(ctx context.Context, p, ref string, revision int64) error {
	return a.remove(ctx, p, "mcp-connections", ref, revision)
}
