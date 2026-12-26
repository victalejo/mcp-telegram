package telegram

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/query/dialogs"
	"github.com/gotd/td/tg"
)

const (
	maxKnownDialogs    = 1000
	dialogsReadBackoff = 5 * time.Minute
)

// rememberPeers feeds the users and chats that come with chat lists and
// messages into peers.Manager. Telegram only accepts the ID of a user or
// channel together with its access hash, so without this a tool could list a
// chat that no other tool can open.
func rememberPeers(pm *atomic.Pointer[peers.Manager]) telegram.Middleware {
	return telegram.MiddlewareFunc(func(next tg.Invoker) telegram.InvokeFunc {
		return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
			if err := next.Invoke(ctx, input, output); err != nil {
				return err
			}
			if manager := pm.Load(); manager != nil {
				if users, chats := responseEntities(output); len(users) > 0 || len(chats) > 0 {
					// The response itself is good: failing to remember its
					// peers must not fail the call.
					_ = manager.Apply(ctx, users, chats)
				}
			}
			return nil
		}
	})
}

func responseEntities(output bin.Decoder) ([]tg.UserClass, []tg.ChatClass) {
	switch v := output.(type) {
	case *tg.MessagesDialogsBox:
		if result, ok := v.Dialogs.AsModified(); ok {
			return result.GetUsers(), result.GetChats()
		}
	case *tg.MessagesMessagesBox:
		if result, ok := v.Messages.AsModified(); ok {
			return result.GetUsers(), result.GetChats()
		}
	}
	return nil, nil
}

// resolveByID looks up a user or channel. If that fails, its access hash may be
// unknown because the server has just started, so it reads the chat list, which
// rememberPeers learns from, and tries again.
func resolveByID[P peers.Peer](ctx context.Context, c *Client, id int64, resolve func(context.Context, int64) (P, error)) (P, error) {
	peer, err := resolve(ctx, id)
	if err == nil || c.readDialogs(ctx) != nil {
		return peer, err
	}
	return resolve(ctx, id)
}

// readDialogs goes through the chat list, at most once every few minutes so
// that wrong IDs do not cause a flood of requests.
func (c *Client) readDialogs(ctx context.Context) error {
	c.dialogsMu.Lock()
	defer c.dialogsMu.Unlock()
	if time.Since(c.dialogsRead) < dialogsReadBackoff {
		return nil
	}
	iter := dialogs.NewQueryBuilder(c.API()).GetDialogs().BatchSize(100).Iter()
	for count := 0; count < maxKnownDialogs && iter.Next(ctx); count++ {
	}
	if err := iter.Err(); err != nil {
		return err
	}
	c.dialogsRead = time.Now()
	return nil
}
