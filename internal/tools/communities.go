package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type communitiesInput struct{}

func registerCommunities(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_communities",
		Description: "List the communities you joined and their groups and channels. Only chats with 'read' permission are shown.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input communitiesInput) (*mcp.CallToolResult, any, error) {
		return handleCommunities(ctx, deps), nil, nil
	})
}

func handleCommunities(ctx context.Context, deps *Deps) *mcp.CallToolResult {
	joined, err := deps.API.CommunitiesGetJoinedCommunities(ctx)
	if err != nil {
		return apiError("list communities", err)
	}

	var sections []string
	for _, chat := range joined.GetChats() {
		community, ok := chat.(*tg.Community)
		if !ok {
			continue
		}
		chats, err := communityChats(ctx, deps, community)
		if err != nil {
			return apiError(fmt.Sprintf("read community %d", community.ID), err)
		}
		// A community without readable chats is left out entirely, so its name
		// does not reveal a membership outside the whitelist.
		if len(chats) > 0 {
			sections = append(sections, community.Title+"\n"+strings.Join(chats, "\n"))
		}
	}
	if len(sections) == 0 {
		return textResult("No communities with whitelisted chats found.")
	}
	return textResult(strings.Join(sections, "\n\n"))
}

func communityChats(ctx context.Context, deps *Deps, community *tg.Community) ([]string, error) {
	result, err := deps.API.ChannelsGetFullChannel(ctx, &tg.InputChannel{
		ChannelID:  community.ID,
		AccessHash: community.AccessHash,
	})
	if err != nil {
		return nil, err
	}
	full, ok := result.FullChat.(*tg.CommunityFull)
	if !ok {
		return nil, fmt.Errorf("unexpected response type %T", result.FullChat)
	}

	entities := newEntities(result.Users, result.Chats)
	var lines []string
	for _, linked := range full.LinkedPeers {
		identity, ref, name, kind := describePeer(linked.Peer, entities)
		if deps.ACL.Allowed(identity, config.PermRead) {
			lines = append(lines, fmt.Sprintf("- %s (%s) [%s]", name, ref, kind))
		}
	}
	return lines, nil
}
