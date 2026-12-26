package tools

import (
	"strings"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func channelPost(channelID int64, id, date int, text string) *tg.Message {
	return &tg.Message{ID: id, PeerID: &tg.PeerChannel{ChannelID: channelID}, Date: date, Message: text}
}

func TestHandleFeed(t *testing.T) {
	pages := [][]tg.MessageClass{
		{channelPost(200, 9, 1000, "newest"), channelPost(999, 3, 900, "hidden")},
		{channelPost(999, 2, 700, "hidden"), channelPost(200, 8, 800, "older")},
		{},
	}
	var offsets []tg.FeedPosition
	handler := func(request bin.Encoder) bin.Encoder {
		offsets = append(offsets, request.(*tg.FeedGetFeedRequest).OffsetPosition)
		return &tg.FeedFeedMessages{Messages: pages[len(offsets)-1], Chats: []tg.ChatClass{
			&tg.Channel{ID: 200, Title: "News", Photo: &tg.ChatPhotoEmpty{}},
			&tg.Channel{ID: 999, Title: "Secret", Photo: &tg.ChatPhotoEmpty{}},
		}}
	}

	deps, _ := newFakeDeps(t, handler, config.PermRead)
	result := handleFeed(ctx, deps, feedInput{})
	wantText(t, result, "News (channel:200) [9]", "newest\nNews (channel:200) [8]", "older", "use offset=800:200:8")
	if text := resultText(result); strings.Contains(text, "idden") || strings.Contains(text, "Secret") || strings.Contains(text, "999") {
		t.Errorf("the feed leaks a channel outside the whitelist: %q", text)
	}
	if len(offsets) != 3 || !offsets[0].Zero() || offsets[1].Date != 900 || offsets[2].Date != 700 {
		t.Errorf("offsets = %+v", offsets)
	}

	offsets = nil
	wantText(t, handleFeed(ctx, deps, feedInput{Limit: 1, Offset: "1500:200:12"}), "use offset=1000:200:9")
	if len(offsets) != 1 || offsets[0].Date != 1500 || offsets[0].ID != 12 {
		t.Errorf("offsets = %+v", offsets)
	}
	wantError(t, handleFeed(ctx, deps, feedInput{Offset: "yesterday"}), "invalid offset")
}

func TestHandleCommunities(t *testing.T) {
	handler := func(request bin.Encoder) bin.Encoder {
		r, ok := request.(*tg.ChannelsGetFullChannelRequest)
		if !ok {
			return &tg.MessagesChats{Chats: []tg.ChatClass{
				&tg.Community{ID: 1, AccessHash: 11, Title: "Go users", Photo: &tg.ChatPhotoEmpty{}},
				&tg.Community{ID: 2, AccessHash: 12, Title: "Secret club", Photo: &tg.ChatPhotoEmpty{}},
			}}
		}
		linked := []tg.CommunityPeer{{Peer: &tg.PeerChannel{ChannelID: 999}}}
		if r.Channel.(*tg.InputChannel).ChannelID == 1 {
			linked = append(linked, tg.CommunityPeer{Peer: channelChat.peer})
		}
		return &tg.MessagesChatFull{
			FullChat: &tg.CommunityFull{LinkedPeers: linked, ChatPhoto: &tg.PhotoEmpty{}},
			Chats: []tg.ChatClass{
				&tg.Channel{ID: 200, Title: "News", Broadcast: true, Photo: &tg.ChatPhotoEmpty{}},
				&tg.Channel{ID: 999, Title: "Hidden", Photo: &tg.ChatPhotoEmpty{}},
			},
		}
	}

	deps, _ := newFakeDeps(t, handler, config.PermRead)
	if got, want := resultText(handleCommunities(ctx, deps)), "Go users\n- News (channel:200) [channel]"; got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
	deps, _ = newFakeDeps(t, handler)
	wantText(t, handleCommunities(ctx, deps), "No communities with whitelisted chats found.")
}
