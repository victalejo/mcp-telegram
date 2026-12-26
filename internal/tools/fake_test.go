package tools

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/acl"
	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeTelegram answers API calls from a handler. Requests and responses go
// through the real wire encoding, so a request Telegram could not parse fails
// the call instead of passing unnoticed.
type fakeTelegram struct {
	requests []bin.Encoder
	handler  func(request bin.Encoder) bin.Encoder
}

func (f *fakeTelegram) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	f.requests = append(f.requests, input)

	var buf bin.Buffer
	if err := input.Encode(&buf); err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	response := f.handler(input)
	if response == nil {
		return fmt.Errorf("unexpected request %T", input)
	}
	if err, ok := response.(failure); ok {
		return err
	}
	buf.Reset()
	if err := response.Encode(&buf); err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	return output.Decode(&buf)
}

// failure is a handler response that makes the call fail.
type failure string

func (f failure) Error() string            { return string(f) }
func (f failure) Encode(*bin.Buffer) error { return f }

// requestOf returns the only request of the given type, or nil if none was sent.
func requestOf[T any](t *testing.T, f *fakeTelegram) *T {
	t.Helper()
	var found *T
	for _, request := range f.requests {
		if r, ok := request.(any).(*T); ok {
			if found != nil {
				t.Fatalf("more than one %T was sent", r)
			}
			found = r
		}
	}
	return found
}

var (
	userChat    = chatFixture{ref: "user:100", peer: &tg.PeerUser{UserID: 100}, resolved: &mockPeer{inputPeer: &tg.InputPeerUser{UserID: 100, AccessHash: 1}}}
	groupChat   = chatFixture{ref: "chat:300", peer: &tg.PeerChat{ChatID: 300}, resolved: &mockPeer{inputPeer: &tg.InputPeerChat{ChatID: 300}}}
	channelChat = chatFixture{ref: "channel:200", peer: &tg.PeerChannel{ChannelID: 200}, resolved: &mockChannelPeer{
		inputPeer:    &tg.InputPeerChannel{ChannelID: 200, AccessHash: 2},
		inputChannel: &tg.InputChannel{ChannelID: 200, AccessHash: 2},
	}}
)

type chatFixture struct {
	ref      string
	peer     tg.PeerClass
	resolved Peer
}

// newFakeDeps whitelists the three chat fixtures with the given permissions.
func newFakeDeps(t *testing.T, handler func(bin.Encoder) bin.Encoder, perms ...config.Permission) (*Deps, *fakeTelegram) {
	t.Helper()
	fixtures := []chatFixture{userChat, groupChat, channelChat}

	var rules []config.ChatRule
	if len(perms) > 0 {
		for _, fixture := range fixtures {
			rules = append(rules, config.ChatRule{Match: fixture.ref, Permissions: perms})
		}
	}
	checker, err := acl.NewChecker(config.ACLConfig{Chats: rules})
	if err != nil {
		t.Fatal(err)
	}

	fake := &fakeTelegram{handler: handler}
	return &Deps{
		Resolver: &dynamicMockResolver{fn: func(_ context.Context, ref string) (Peer, acl.PeerIdentity, error) {
			for _, fixture := range fixtures {
				if fixture.ref == ref {
					return fixture.resolved, chatIdentity(fixture.peer), nil
				}
			}
			return nil, acl.PeerIdentity{}, fmt.Errorf("unknown peer %s", ref)
		}},
		API:    tg.NewClient(fake),
		ACL:    checker,
		Limits: config.LimitsConfig{MaxMessagesPerRequest: 50, MaxDialogsPerRequest: 100},
	}, fake
}

func messagesIn(p tg.PeerClass, ids ...int) *tg.MessagesMessages {
	result := &tg.MessagesMessages{}
	for _, id := range ids {
		result.Messages = append(result.Messages, &tg.Message{ID: id, PeerID: p, Date: 1700000000, Message: fmt.Sprintf("text %d", id)})
	}
	return result
}

func wantText(t *testing.T, result *mcp.CallToolResult, parts ...string) {
	t.Helper()
	if result.IsError {
		t.Fatalf("unexpected error: %s", resultText(result))
	}
	for _, part := range parts {
		if !strings.Contains(resultText(result), part) {
			t.Errorf("result = %q, want it to contain %q", resultText(result), part)
		}
	}
}

func wantError(t *testing.T, result *mcp.CallToolResult, part string) {
	t.Helper()
	if !result.IsError || !strings.Contains(resultText(result), part) {
		t.Errorf("result = %q (error: %v), want an error containing %q", resultText(result), result.IsError, part)
	}
}
