package telegram

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

// newClientWithDialog returns a client of an account with a single chat, whose
// user can only be looked up with the right access hash.
func newClientWithDialog(t *testing.T) (client *Client, dialogRequests *int) {
	t.Helper()
	ana := &tg.User{ID: 100, FirstName: "Ana"}
	ana.SetAccessHash(42)
	dialogRequests = new(int)
	server := telegram.InvokeFunc(func(_ context.Context, input bin.Encoder, output bin.Decoder) error {
		switch request := input.(type) {
		case *tg.UsersGetUsersRequest:
			result := output.(*tg.UserClassVector)
			if user, ok := request.ID[0].(*tg.InputUser); ok && user.UserID == ana.ID && user.AccessHash == ana.AccessHash {
				result.Elems = []tg.UserClass{ana}
			}
		case *tg.MessagesGetDialogsRequest:
			*dialogRequests++
			output.(*tg.MessagesDialogsBox).Dialogs = &tg.MessagesDialogs{
				Dialogs: []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerUser{UserID: ana.ID}}},
				Users:   []tg.UserClass{ana},
			}
		default:
			t.Errorf("unexpected request %T", input)
		}
		return nil
	})

	var pm atomic.Pointer[peers.Manager]
	api := tg.NewClient(rememberPeers(&pm).Handle(server))
	pm.Store(peers.Options{}.Build(api))
	client = &Client{api: api, peers: pm.Load(), ready: make(chan struct{})}
	close(client.ready)
	return client, dialogRequests
}

func TestResolvePeerForTool_UnknownUserReadsDialogs(t *testing.T) {
	client, dialogRequests := newClientWithDialog(t)
	peer, _, err := client.ResolvePeerForTool(context.Background(), "user:100")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if name := FormatPeerName(peer); name != "Ana" {
		t.Errorf("name = %q, want Ana", name)
	}

	for range 3 {
		if _, _, err := client.ResolvePeerForTool(context.Background(), "user:999"); err == nil {
			t.Error("expected an error for a user that does not exist")
		}
	}
	if *dialogRequests != 1 {
		t.Errorf("read the chat list %d times, want 1", *dialogRequests)
	}
}

func TestResolvePeerForTool_ListedUserIsKnown(t *testing.T) {
	client, dialogRequests := newClientWithDialog(t)
	if _, err := client.API().MessagesGetDialogs(context.Background(), &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.ResolvePeerForTool(context.Background(), "user:100"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if *dialogRequests != 1 {
		t.Errorf("read the chat list %d times, want only the listing", *dialogRequests)
	}
}
