package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxMembersPerRequest is the largest page channels.getParticipants returns.
const maxMembersPerRequest = 200

type membersInput struct {
	Chat   string `json:"chat" jsonschema:"Group or channel reference: @username, chat:ID, or channel:ID"`
	Query  string `json:"query,omitempty" jsonschema:"Only return members whose name or username matches this text"`
	Admins bool   `json:"admins,omitempty" jsonschema:"Only return administrators"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Max members to return (default from config)"`
	Offset int    `json:"offset,omitempty" jsonschema:"Number of members to skip, for pagination"`
}

type member struct {
	userID int64
	role   string // empty for regular members
	tag    string // custom title shown next to the name
}

func registerMembers(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_members",
		Description: "List the members of a whitelisted group or channel with their role and tag. Channels only show members to their administrators.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input membersInput) (*mcp.CallToolResult, any, error) {
		return handleMembers(ctx, deps, input), nil, nil
	})
}

func handleMembers(ctx context.Context, deps *Deps, input membersInput) *mcp.CallToolResult {
	if input.Admins && input.Query != "" {
		return toolError("admins and query cannot be combined")
	}
	if input.Offset < 0 {
		return toolError("offset must not be negative")
	}
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}
	limit := min(clampLimit(input.Limit, deps.Limits.MaxDialogsPerRequest), maxMembersPerRequest)

	var (
		members  []member
		entities peer.Entities
		total    int
		err      error
	)
	switch p := chat.peer.InputPeer().(type) {
	case *tg.InputPeerChannel:
		channel, ok := chat.peer.(ChannelPeer)
		if !ok {
			return toolError(fmt.Sprintf("%s is not a channel", input.Chat))
		}
		members, entities, total, err = channelMembers(ctx, deps, channel, input, limit)
	case *tg.InputPeerChat:
		members, entities, err = groupMembers(ctx, deps, p.ChatID, input)
		total = len(members)
		members = members[min(input.Offset, total):]
		members = members[:min(limit, len(members))]
	default:
		return toolError(fmt.Sprintf("%s is a private chat and has no members", input.Chat))
	}
	if err != nil {
		return apiError("list members", err)
	}
	if len(members) == 0 {
		return textResult("No members found.")
	}

	lines := make([]string, 0, len(members)+1)
	for _, m := range members {
		_, ref, name, _ := describePeer(&tg.PeerUser{UserID: m.userID}, entities)
		line := fmt.Sprintf("- %s (%s)", name, ref)
		if m.role != "" {
			line += " [" + m.role + "]"
		}
		if m.tag != "" {
			line += " tag:" + m.tag
		}
		lines = append(lines, line)
	}
	if next := input.Offset + len(members); next < total {
		lines = append(lines, fmt.Sprintf("\n[%d of %d members shown, use offset=%d to load more]", len(members), total, next))
	}
	return textResult(strings.Join(lines, "\n"))
}

func channelMembers(ctx context.Context, deps *Deps, channel ChannelPeer, input membersInput, limit int) ([]member, peer.Entities, int, error) {
	var filter tg.ChannelParticipantsFilterClass = &tg.ChannelParticipantsRecent{}
	switch {
	case input.Admins:
		filter = &tg.ChannelParticipantsAdmins{}
	case input.Query != "":
		filter = &tg.ChannelParticipantsSearch{Q: input.Query}
	}

	response, err := deps.API.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{
		Channel: channel.InputChannel(),
		Filter:  filter,
		Offset:  input.Offset,
		Limit:   limit,
	})
	if err != nil {
		return nil, peer.Entities{}, 0, err
	}
	result, ok := response.(*tg.ChannelsChannelParticipants)
	if !ok {
		return nil, peer.Entities{}, 0, fmt.Errorf("unexpected response type %T", response)
	}

	var members []member
	for _, participant := range result.Participants {
		switch p := participant.(type) {
		case *tg.ChannelParticipant:
			members = append(members, member{userID: p.UserID, tag: p.Rank})
		case *tg.ChannelParticipantSelf:
			members = append(members, member{userID: p.UserID, tag: p.Rank})
		case *tg.ChannelParticipantAdmin:
			members = append(members, member{userID: p.UserID, role: "admin", tag: p.Rank})
		case *tg.ChannelParticipantCreator:
			members = append(members, member{userID: p.UserID, role: "owner", tag: p.Rank})
		}
	}
	// The count is not reliable when searching: it can exceed the number of
	// matches. A page that is not full is the last one.
	total := result.Count
	if len(result.Participants) < limit {
		total = input.Offset + len(result.Participants)
	}
	return members, newEntities(result.Users, result.Chats), total, nil
}

// groupMembers returns all matching members of a basic group: Telegram has no
// server-side paging or filtering for them.
func groupMembers(ctx context.Context, deps *Deps, chatID int64, input membersInput) ([]member, peer.Entities, error) {
	result, err := deps.API.MessagesGetFullChat(ctx, chatID)
	if err != nil {
		return nil, peer.Entities{}, err
	}
	full, ok := result.FullChat.(*tg.ChatFull)
	if !ok {
		return nil, peer.Entities{}, fmt.Errorf("unexpected response type %T", result.FullChat)
	}
	participants, ok := full.Participants.(*tg.ChatParticipants)
	if !ok {
		return nil, peer.Entities{}, fmt.Errorf("the member list is not available")
	}

	entities := newEntities(result.Users, result.Chats)
	query := strings.ToLower(input.Query)
	var members []member
	for _, participant := range participants.Participants {
		var m member
		switch p := participant.(type) {
		case *tg.ChatParticipant:
			m = member{userID: p.UserID, tag: p.Rank}
		case *tg.ChatParticipantAdmin:
			m = member{userID: p.UserID, role: "admin", tag: p.Rank}
		case *tg.ChatParticipantCreator:
			m = member{userID: p.UserID, role: "owner", tag: p.Rank}
		default:
			continue
		}
		if input.Admins && m.role == "" {
			continue
		}
		_, ref, name, _ := describePeer(&tg.PeerUser{UserID: m.userID}, entities)
		if !strings.Contains(strings.ToLower(name+" "+ref), query) {
			continue
		}
		members = append(members, m)
	}
	return members, entities, nil
}
