// Copyright 2021 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package matrix // import "github.com/wabarc/wayback/service/matrix"

import (
	"context"
	"strings"
	"sync"

	"github.com/wabarc/logger"
	"github.com/wabarc/wayback"
	"github.com/wabarc/wayback/config"
	"github.com/wabarc/wayback/errors"
	"github.com/wabarc/wayback/metrics"
	"github.com/wabarc/wayback/pooling"
	"github.com/wabarc/wayback/publish"
	"github.com/wabarc/wayback/reduxer"
	"github.com/wabarc/wayback/service"
	"github.com/wabarc/wayback/storage"
	"github.com/wabarc/wayback/template/render"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	matrix "maunium.net/go/mautrix"
)

// Interface guard
var _ service.Servicer = (*Matrix)(nil)

// ErrServiceClosed is returned by the Service's Serve method after a call to Shutdown.
var ErrServiceClosed = errors.New("matrix: Service closed")

// Matrix represents a Matrix service in the application
type Matrix struct {
	ctx    context.Context
	opts   *config.Options
	pool   *pooling.Pool
	client *matrix.Client
	store  *storage.Storage
	pub    *publish.Publish
	sync.RWMutex
}

// New Matrix struct.
func New(ctx context.Context, opts service.Options) (*Matrix, error) {
	if !opts.Config.MatrixEnabled() {
		return nil, errors.New("missing required environment variable, skipped")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	client, err := matrix.NewClient(opts.Config.MatrixHomeserver(), "", "")
	if err != nil {
		return nil, errors.Wrap(err, "dial Matrix client got unpredictable error")
	}
	_, err = client.Login(ctx, &matrix.ReqLogin{
		Type:             matrix.AuthTypePassword,
		Identifier:       matrix.UserIdentifier{Type: matrix.IdentifierTypeUser, User: opts.Config.MatrixUserID()},
		Password:         opts.Config.MatrixPassword(),
		StoreCredentials: true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "login to Matrix got unpredictable error")
	}

	return &Matrix{
		ctx:    ctx,
		client: client,
		store:  opts.Storage,
		opts:   opts.Config,
		pool:   opts.Pool,
		pub:    opts.Publish,
	}, nil
}

// Serve loop request direct messages from the Matrix server.
// Serve returns an error.
func (m *Matrix) Serve() error {
	if m.client == nil {
		return errors.New("Must initialize Matrix client.")
	}
	logger.Warn("Serving Matrix account: %s", m.opts.MatrixUserID())

	syncer := m.client.Syncer.(*matrix.DefaultSyncer)
	// Listen join room invite event from user
	syncer.OnEventType(event.StateMember, func(ctx context.Context, ev *event.Event) {
		ms := ev.Content.AsMember().Membership
		if ms == event.MembershipInvite {
			logger.Debug("StateMember event id: %s, event type: %s, event content: %v", ev.ID, ev.Type.Type, ev.Content.Raw)
			if _, err := m.client.JoinRoomByID(m.ctx, ev.RoomID); err != nil {
				logger.Error("accept invitation from sender failure, error: %v", err)
			}
		}
	})
	// Listen message event from user
	syncer.OnEventType(event.EventMessage, func(ctx context.Context, ev *event.Event) {
		logger.Debug("event: %#v", ev)
		go func(ev *event.Event) {
			// Do not handle message event:
			// 1. Sent by self
			// 2. Message was deleted (when ev.Unsigned.RedactedBecause not nil)
			// 3. Message from official message, notice etc
			if ev.Sender == id.UserID(m.opts.MatrixUserID()) || ev.Unsigned.RedactedBecause != nil || ev.Sender == "@server:matrix.org" {
				return
			}

			metrics.IncrementWayback(metrics.ServiceMatrix, metrics.StatusRequest)
			bucket := pooling.Bucket{
				Request: func(ctx context.Context) error {
					if err := m.process(ctx, ev); err != nil {
						logger.Error("process request failure, error: %v", err)
						// nolint:errcheck
						m.reply(ev, service.MsgWaybackRetrying)
						return err
					}
					metrics.IncrementWayback(metrics.ServiceMatrix, metrics.StatusSuccess)
					// m.destroyRoom(ev.RoomID)
					return nil
				},
				Fallback: func(_ context.Context) error {
					metrics.IncrementWayback(metrics.ServiceMatrix, metrics.StatusFailure)
					return m.reply(ev, service.MsgWaybackTimeout)
				},
			}
			m.pool.Put(bucket)
		}(ev)
	})
	syncer.OnEventType(event.EventEncrypted, func(ctx context.Context, ev *event.Event) {
		logger.Error("Unsupported encryption message")
		// logger.Debug("event: %v", ev)
		// if err := m.process(context.Background(), ev); err != nil {
		// 	logger.Error("process request failure, error: %v", err)
		// }
		// m.destroyRoom(ev.RoomID)
	})

	go func() {
		if err := m.client.Sync(); err != nil {
			logger.Warn("sync failed: %v", err)
		}
	}()

	// Block until context done
	<-m.ctx.Done()

	return ErrServiceClosed
}

// Shutdown shuts down the Matrix service, it always retuan a nil error.
func (m *Matrix) Shutdown() error {
	if m.client != nil {
		// Stopping sync and logout all sessions
		m.client.StopSync()
		// nolint:errcheck
		m.client.LogoutAll(m.ctx)
	}

	return nil
}

func (m *Matrix) process(ctx context.Context, ev *event.Event) error {
	if ev.Sender == "" {
		logger.Warn("without sender")
		return errors.New("Matrix: without sender")
	}
	logger.Debug("event id: %s, event type: %s, event content: %v", ev.ID, ev.Type.Type, ev.Content)

	if content := ev.Content.Parsed.(*event.MessageEventContent); content.MsgType != event.MsgText {
		logger.Debug("only support text message, current msgtype: %v", content.MsgType)
		return errors.New("Matrix: only support text message")
	}

	text := ev.Content.AsMessage().Body
	logger.Debug("from: %s message: %s", ev.Sender, text)

	if strings.Contains(text, config.PB_SLUG) {
		return m.playback(ev)
	}

	urls := service.MatchURL(m.opts, text)
	if len(urls) == 0 {
		logger.Warn("archives failure, no valid URL.")
		// Redact message
		m.redact(ev, "no valid URL. Original message: "+text)
		return errors.New("Matrix: no valid URL")
	}

	do := func(cols []wayback.Collect, rdx reduxer.Reduxer) error {
		logger.Debug("reduxer: %#v", rdx)

		body := render.ForReply(&render.Matrix{Cols: cols}).String()
		if err := m.reply(ev, body); err != nil {
			return errors.Wrap(err, "send to Matrix room failed")
		}
		// Redact message
		m.redact(ev, "wayback completed. original message: "+text)

		// Mark message as receipt
		if err := m.client.MarkRead(m.ctx, ev.RoomID, ev.ID); err != nil {
			logger.Error("mark message as receipt failure: %v", err)
		}

		m.pub.Spread(ctx, rdx, cols, publish.FlagMatrix)
		return nil
	}

	return service.Wayback(ctx, m.opts, urls, do)
}

func (m *Matrix) playback(ev *event.Event) error {
	text := ev.Content.AsMessage().Body
	urls := service.MatchURL(m.opts, text)
	// Redact message
	defer m.redact(ev, "no valid URL. Original message: "+text)
	if len(urls) == 0 {
		logger.Warn("playback failure, no valid URL.")
		return errors.New("Matrix: no valid URL")
	}

	cols, err := wayback.Playback(m.ctx, m.opts, urls...)
	if err != nil {
		return errors.Wrap(err, "matrix: playback failed")
	}

	body := render.ForReply(&render.Matrix{Cols: cols}).String()
	if err := m.reply(ev, body); err != nil {
		return errors.Wrap(err, "send to Matrix room failed")
	}

	return nil
}

func (m *Matrix) reply(ev *event.Event, msg string) error {
	content := &event.MessageEventContent{
		FormattedBody: msg,
		Format:        event.FormatHTML,
		MsgType:       event.MsgText,
	}
	content.SetReply(ev)
	if _, err := m.client.SendMessageEvent(m.ctx, ev.RoomID, event.EventMessage, content); err != nil {
		return err
	}
	return nil
}

func (m *Matrix) redact(ev *event.Event, reason string) {
	if ev.ID == "" || ev.RoomID == "" || m.client == nil {
		return
	}
	extra := matrix.ReqRedact{Reason: reason}
	if _, err := m.client.RedactEvent(m.ctx, ev.RoomID, ev.ID, extra); err != nil {
		logger.Error("react message failure, error: %v", err)
	}
}
