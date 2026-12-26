package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/acl"
	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/telegram/query/messages"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// chatTarget is a resolved chat that passed the ACL check.
type chatTarget struct {
	ref      string
	peer     Peer
	identity acl.PeerIdentity
}

// resolveChat resolves a chat reference and checks the permission. On failure
// it returns the tool error to report.
func resolveChat(ctx context.Context, deps *Deps, ref string, perm config.Permission) (chatTarget, *mcp.CallToolResult) {
	resolved, identity, err := deps.Resolver.ResolvePeerForTool(ctx, ref)
	if err != nil {
		return chatTarget{}, toolError(fmt.Sprintf("cannot resolve chat: %v", err))
	}
	if !deps.ACL.Allowed(identity, perm) {
		return chatTarget{}, toolError(fmt.Sprintf("access denied: %s does not have '%s' permission", ref, perm))
	}
	return chatTarget{ref: ref, peer: resolved, identity: identity}, nil
}

// fetchMessages loads messages by ID and fails unless all of them belong to
// the chat.
//
// Private chats and basic groups share one ID sequence per account, and
// Telegram looks their messages up by ID alone. Without this check, an ID taken
// from another conversation would bypass the ACL.
func fetchMessages(ctx context.Context, deps *Deps, chat chatTarget, ids ...int) ([]messages.Elem, error) {
	elems, err := messages.NewQueryBuilder(deps.API).GetMessagesWithEntities(ctx, chat.peer.InputPeer(), ids...)
	if err != nil {
		return nil, err
	}

	found := make(map[int]messages.Elem, len(elems))
	for _, elem := range elems {
		if chatIdentity(elem.Msg.GetPeerID()) == (acl.PeerIdentity{Kind: chat.identity.Kind, ID: chat.identity.ID}) {
			found[elem.Msg.GetID()] = elem
		}
	}

	ordered := make([]messages.Elem, 0, len(ids))
	for _, id := range ids {
		elem, ok := found[id]
		if !ok {
			return nil, fmt.Errorf("message %d not found in %s", id, chat.ref)
		}
		ordered = append(ordered, elem)
	}
	return ordered, nil
}

// checkMessages verifies that messages belong to the chat before a call that
// identifies them by ID. Channel message IDs are already scoped to the channel,
// so no request is needed for them.
func checkMessages(ctx context.Context, deps *Deps, chat chatTarget, ids ...int) error {
	if chat.identity.Kind == acl.KindChannel {
		return nil
	}
	_, err := fetchMessages(ctx, deps, chat, ids...)
	return err
}

// fetchMessage loads one regular (non-service) message of the chat.
func fetchMessage(ctx context.Context, deps *Deps, chat chatTarget, id int) (*tg.Message, messages.Elem, error) {
	elems, err := fetchMessages(ctx, deps, chat, id)
	if err != nil {
		return nil, messages.Elem{}, err
	}
	msg, ok := elems[0].Msg.(*tg.Message)
	if !ok {
		return nil, messages.Elem{}, fmt.Errorf("message %d is a service message", id)
	}
	return msg, elems[0], nil
}

func chatIdentity(p tg.PeerClass) acl.PeerIdentity {
	switch p := p.(type) {
	case *tg.PeerUser:
		return acl.PeerIdentity{Kind: acl.KindUser, ID: p.UserID}
	case *tg.PeerChat:
		return acl.PeerIdentity{Kind: acl.KindChat, ID: p.ChatID}
	case *tg.PeerChannel:
		return acl.PeerIdentity{Kind: acl.KindChannel, ID: p.ChannelID}
	default:
		return acl.PeerIdentity{}
	}
}

// describePeer returns the ACL identity, reference, name and type of a peer
// that came with an API response.
func describePeer(p tg.PeerClass, entities peer.Entities) (identity acl.PeerIdentity, ref, name, kind string) {
	return identityFromElem(displayPeer(p), entities)
}

// displayPeer converts a peer for identification and display only: the result
// has no access hash and cannot be used in requests.
func displayPeer(p tg.PeerClass) tg.InputPeerClass {
	switch p := p.(type) {
	case *tg.PeerUser:
		return &tg.InputPeerUser{UserID: p.UserID}
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}
	case *tg.PeerChannel:
		return &tg.InputPeerChannel{ChannelID: p.ChannelID}
	default:
		return &tg.InputPeerEmpty{}
	}
}

func newEntities(users []tg.UserClass, chats []tg.ChatClass) peer.Entities {
	return peer.EntitiesFromResult(&tg.MessagesMessages{Users: users, Chats: chats})
}

// withoutDownloads returns deps for tools that list messages of many chats,
// where downloading every attachment would be a surprise.
func withoutDownloads(deps *Deps) *Deps {
	quiet := *deps
	quiet.Media = config.MediaConfig{}
	return &quiet
}

// clampLimit applies the configured maximum to a requested number of items.
func clampLimit(requested, maximum int) int {
	if requested <= 0 || requested > maximum {
		return maximum
	}
	return requested
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

// apiError reports a failed Telegram call, pointing out when the reason is the
// lack of a Premium subscription.
func apiError(action string, err error) *mcp.CallToolResult {
	text := fmt.Sprintf("failed to %s: %v", action, err)
	if strings.Contains(err.Error(), "PREMIUM") || strings.Contains(err.Error(), "RICH_MESSAGE_UNSUPPORTED") {
		text += " (Telegram Premium is required, or the free quota is used up)"
	}
	return toolError(text)
}
