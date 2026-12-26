package tools

import (
	"slices"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connect serves the tools over an in-memory transport, like a real MCP client
// would see them.
func connect(t *testing.T, deps *Deps) *mcp.ClientSession {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	Register(server, deps)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func TestRegister(t *testing.T) {
	deps, _ := newFakeDeps(t, nil)
	list, err := connect(t, deps).ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	want := []string{
		"tg_communities", "tg_compose", "tg_delete", "tg_dialogs", "tg_draft", "tg_edit", "tg_feed", "tg_forward",
		"tg_history", "tg_mark_read", "tg_me", "tg_members", "tg_message", "tg_pin", "tg_react", "tg_read_file", "tg_scheduled",
		"tg_search", "tg_search_global", "tg_send", "tg_summarize", "tg_topics", "tg_transcribe", "tg_translate",
		"tg_vote",
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

func TestHistory_OverMCP(t *testing.T) {
	deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		result := messagesIn(channelChat.peer, 5)
		result.Messages = append(result.Messages, &tg.MessageService{ID: 4, PeerID: channelChat.peer, Date: 1700000000, Action: &tg.MessageActionPinMessage{}})
		return result
	}, config.PermRead)
	result, err := connect(t, deps).CallTool(ctx, &mcp.CallToolParams{
		Name:      "tg_history",
		Arguments: map[string]any{"chat": channelChat.ref, "topic": 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, result, "[5]", "text 5", "[4]", "[service: pinned a message]")
	if req := requestOf[tg.MessagesGetRepliesRequest](t, fake); req == nil || req.MsgID != 7 {
		t.Errorf("the topic was not requested: %v", fake.requests)
	}
}
