package platform

import (
	"context"
	"encoding/json"
	"time"
)

type AgentMessage struct {
	Role    string   `json:"role,omitempty"`
	Text    string   `json:"text"`
	FileIDs []string `json:"fileIds,omitempty"`
}
type AgentRunInput struct {
	RequestID      string         `json:"requestId"`
	GroupID        string         `json:"groupId"`
	ConversationID string         `json:"conversationId,omitempty"`
	Messages       []AgentMessage `json:"messages"`
}
type AgentResult struct {
	Messages []AgentMessage `json:"messages"`
}
type AgentRun struct {
	RunID     string       `json:"runId"`
	Status    string       `json:"status"`
	ErrorCode string       `json:"errorCode,omitempty"`
	Result    *AgentResult `json:"result,omitempty"`
}
type AgentChatInput struct {
	RequestID string   `json:"requestId"`
	Seq       int64    `json:"seq"`
	Text      string   `json:"text"`
	FileIDs   []string `json:"fileIds,omitempty"`
}
type AgentChatTurn struct {
	AgentChatInput
	AuthorID  string       `json:"authorId"`
	CreatedAt time.Time    `json:"createdAt"`
	Status    string       `json:"status"`
	ErrorCode string       `json:"errorCode,omitempty"`
	Result    *AgentResult `json:"result,omitempty"`
}
type AgentChat struct {
	ID        string          `json:"id"`
	GroupID   string          `json:"groupId"`
	Title     string          `json:"title"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
	ExpiresAt time.Time       `json:"expiresAt"`
	LastSeq   int64           `json:"lastSeq"`
	Pending   bool            `json:"pending"`
	Turns     []AgentChatTurn `json:"turns,omitempty"`
}
type AgentMemoryEntry struct {
	Key         string    `json:"key"`
	Revision    string    `json:"revision"`
	PayloadJSON string    `json:"payloadJson"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
type AgentMemoryRequest struct {
	Op          string `json:"op"`
	Key         string `json:"key,omitempty"`
	Revision    string `json:"revision,omitempty"`
	PayloadJSON string `json:"payloadJson,omitempty"`
}

// Memory operates on shared group memory only. An absent revision on set
// creates a new entry. Editing an existing entry requires its current UUID.
func (a *AgentsClient) Memory(ctx context.Context, p, group string, in AgentMemoryRequest) (AgentItems[AgentMemoryEntry], error) {
	var out AgentItems[AgentMemoryEntry]
	if !agentID(group) || (in.Revision != "" && !agentID(in.Revision)) {
		return out, ErrInvalidInput
	}
	switch in.Op {
	case "list", "get":
		if (in.Op == "get") != (in.Key != "") || in.Revision != "" || in.PayloadJSON != "" {
			return out, ErrInvalidInput
		}
	case "set", "patch":
		if in.Key == "" || !json.Valid([]byte(in.PayloadJSON)) || (in.Op == "patch" && in.Revision == "") {
			return out, ErrInvalidInput
		}
	case "delete":
		if in.Key == "" || in.Revision == "" || in.PayloadJSON != "" {
			return out, ErrInvalidInput
		}
	default:
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "POST", "agent-groups/"+group+"/memory", nil, in, &out)
	return out, err
}

func (a *AgentsClient) StartRun(ctx context.Context, p string, in AgentRunInput) (AgentRun, error) {
	var out AgentRun
	if !agentID(in.RequestID) || !agentID(in.GroupID) {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "POST", "agent-runs", nil, in, &out)
	return out, err
}
func (a *AgentsClient) Run(ctx context.Context, p, id string) (AgentRun, error) {
	if !agentID(id) {
		return AgentRun{}, ErrInvalidInput
	}
	return agentRead[AgentRun](ctx, a, p, "agent-runs/"+id, nil)
}
func (a *AgentsClient) Chats(ctx context.Context, p string) (AgentItems[AgentChat], error) {
	return agentRead[AgentItems[AgentChat]](ctx, a, p, "agent-chats", nil)
}
func (a *AgentsClient) Chat(ctx context.Context, p, id string) (AgentChat, error) {
	if !agentID(id) {
		return AgentChat{}, ErrInvalidInput
	}
	return agentRead[AgentChat](ctx, a, p, "agent-chats/"+id, nil)
}
func (a *AgentsClient) CreateChat(ctx context.Context, p, group, title string) (AgentChat, error) {
	var out AgentChat
	if !agentID(group) {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "POST", "agent-chats", nil, map[string]string{"groupId": group, "title": title}, &out)
	return out, err
}
func (a *AgentsClient) RenameChat(ctx context.Context, p, id, title string) (AgentChat, error) {
	var out AgentChat
	if !agentID(id) {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "PATCH", "agent-chats/"+id, nil, map[string]string{"title": title}, &out)
	return out, err
}
func (a *AgentsClient) DeleteChat(ctx context.Context, p, id string) error {
	if !agentID(id) {
		return ErrInvalidInput
	}
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := a.request(ctx, p, "DELETE", "agent-chats/"+id, nil, nil, &out); err != nil {
		return err
	}
	if !out.Deleted {
		return ErrResponse
	}
	return nil
}
func (a *AgentsClient) SendChatMessage(ctx context.Context, p, id string, in AgentChatInput) (AgentChat, error) {
	var out AgentChat
	if !agentID(id) || !agentID(in.RequestID) || in.Seq < 1 {
		return out, ErrInvalidInput
	}
	err := a.request(ctx, p, "POST", "agent-chats/"+id+"/messages", nil, in, &out)
	return out, err
}
