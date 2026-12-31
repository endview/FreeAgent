package harness

import (
	"context"
	"time"

	"github.com/endview/freeagent/internal/channelwire"
)

type callbackFeedbackKey struct{}

type ChannelBinding struct {
	Space string `json:"space_id"`
	Title string `json:"title"`
	Chat  string `json:"chat_id"`
	Kind  string `json:"kind"`
}

// A read-only projection: opening Settings never creates a route or a chat.
func (t *TaskService) ChannelBindings(ctx context.Context, source string) (map[string][]ChannelBinding, error) {
	config := t.Config().Channels
	out := map[string][]ChannelBinding{}
	if len(config.Connections) == 0 {
		return out, nil
	}
	rows, err := t.core.Store.db.QueryContext(ctx, `SELECT s.source,split_part(s.external_chat,'/',1),s.id,s.title,s.chat_kind,
		CASE WHEN s.multi_conversation_enabled AND s.active_conversation_id<>'' THEN s.active_conversation_id ELSE s.default_conversation_id END
		FROM fa.spaces s WHERE s.source<>'local' AND ($1::text='' OR s.source=$1) AND (s.source<>'telegram' OR EXISTS
		(SELECT 1 FROM fa.meta WHERE key='telegram/access/'||s.external_chat AND document->>'enabled'='true' AND document->>'space_id'=s.id))
		ORDER BY s.created_at DESC,s.id`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var platform, app string
		var v ChannelBinding
		if err := rows.Scan(&platform, &app, &v.Space, &v.Title, &v.Kind, &v.Chat); err != nil {
			return nil, err
		}
		for _, c := range config.Connections {
			if c.Source == platform && c.ApplicationID == app {
				out[c.ID] = append(out[c.ID], v)
			}
		}
	}
	return out, rows.Err()
}

func WithChannelFeedback(ctx context.Context, feedback *string) context.Context {
	return context.WithValue(ctx, callbackFeedbackKey{}, feedback)
}
func channelFeedback(ctx context.Context, text string) {
	if dest, ok := ctx.Value(callbackFeedbackKey{}).(*string); ok {
		*dest = text
	}
}
func channelFeedbackFallback(ctx context.Context, text string) {
	if dest, ok := ctx.Value(callbackFeedbackKey{}).(*string); ok && *dest == "" {
		*dest = text
	}
}

// Diagnostics are a bounded, generation-local view. Durable execution and
// delivery evidence continues to live in the existing journals.
type channelDiagnostic struct {
	Platform      string                       `json:"platform,omitempty"`
	PlatformAt    string                       `json:"platform_at,omitempty"`
	Problem       string                       `json:"problem,omitempty"`
	LastInbound   string                       `json:"last_inbound,omitempty"`
	LastDelivery  string                       `json:"last_delivery,omitempty"`
	DeliveryState string                       `json:"delivery_state,omitempty"`
	Since         string                       `json:"since"`
	Updated       string                       `json:"updated"`
	Counts        map[string]uint64            `json:"counts"`
	CanReadAll    *bool                        `json:"can_read_all,omitempty"`
	Groups        map[string]map[string]uint64 `json:"groups"`
	Ingress       *channelIngressDiagnostic    `json:"ingress,omitempty"`
}

type channelIngressDiagnostic struct {
	AdvancedAt   string     `json:"advanced_at,omitempty"`
	PendingSince *time.Time `json:"pending_since,omitempty"`
	Retries      uint64     `json:"retries,omitempty"`
	WaitingMS    int64      `json:"waiting_ms,omitempty"`
}

func (d channelDiagnostic) snapshot(now time.Time) channelDiagnostic {
	if d.Ingress != nil && d.Ingress.PendingSince != nil {
		value := *d.Ingress
		value.WaitingMS = max(0, now.Sub(*value.PendingSince).Milliseconds())
		d.Ingress = &value
	}
	return d
}

func newChannelDiagnostic() channelDiagnostic {
	return channelDiagnostic{Since: nowText(), Counts: map[string]uint64{}, Groups: map[string]map[string]uint64{}}
}

func (b *ChannelBridge) observe(id, chat, stage string, count int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.connections[id]; c != nil {
		c.recordObservation(chat, stage, count)
	}
}

func (c *channelConnection) recordObservation(chat, stage string, count int) {
	if c.diagnostic.Counts == nil {
		c.diagnostic = newChannelDiagnostic()
	}
	now := time.Now().UTC()
	d := &c.diagnostic
	d.Updated = now.Format(time.RFC3339Nano)
	d.Counts[stage] += uint64(count)
	switch stage {
	case "connected", "poll_ok":
		d.Platform, d.PlatformAt, d.Problem = "connected", d.Updated, ""
	case "webhook_ready":
		d.Platform, d.PlatformAt, d.Problem = "listening", d.Updated, ""
	case "auth_failed", "lark_bot_missing", "poll_failed", "gateway_failed", "input_failed", "cursor_failed", "token_expired", "account_busy":
		d.Platform, d.PlatformAt, d.Problem = "error", d.Updated, stage
	case "received", "triggered", "not_admitted", "admitted":
		d.LastInbound = d.Updated
	case "delivery_sent", "delivery_failed", "delivery_unknown", "delivery_cancelled":
		d.LastDelivery, d.DeliveryState = d.Updated, stage[len("delivery_"):]
	}
	if c.config.Source == SpaceSourceTelegram {
		if d.Ingress == nil {
			d.Ingress = &channelIngressDiagnostic{}
		}
		v := d.Ingress
		switch stage {
		case "received", channelwire.ObservationInboundRetry:
			if v.PendingSince == nil {
				v.PendingSince = &now
			}
			if stage == channelwire.ObservationInboundRetry {
				v.Retries++
			}
		case channelwire.ObservationInboundAdvance:
			v.AdvancedAt = d.Updated
			v.PendingSince, v.Retries = nil, 0
		case "poll_ok":
			// A fresh poll starts only after the previous batch advances.
			// Also clears a stale wait after a missed progress observation.
			v.PendingSince, v.Retries = nil, 0
		}
	}
	if chat != "" {
		g := d.Groups[chat]
		if g == nil && len(d.Groups) < 128 {
			g = map[string]uint64{}
			d.Groups[chat] = g
		}
		if g != nil {
			g[stage] += uint64(count)
		}
	}
}

func (b *ChannelBridge) Observe(id string, o channelwire.Observation) error {
	if o.Count < 0 || o.Count > 100 {
		return ErrPermissionDenied
	}
	switch o.Stage {
	case "webhook_ready", "auth_failed", "lark_bot_missing", "gateway_failed", "input_failed", "cursor_failed", "token_expired", "account_busy":
		if o.Count != 1 || o.Target != (channelwire.Target{}) || o.CanReadAll != nil {
			return ErrPermissionDenied
		}
	case "connected", "poll_ok", "poll_failed", "received", "filtered", "other_bot_command", "backlog_ignored":
	case channelwire.ObservationInboundRetry, channelwire.ObservationInboundAdvance:
		if o.Count != 1 || o.Target != (channelwire.Target{}) || o.CanReadAll != nil {
			return ErrPermissionDenied
		}
	default:
		return ErrPermissionDenied
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.connections[id]
	valid := c != nil && (o.Target.ChatID == "" || o.Target.Source == c.config.Source && o.Target.ApplicationID == c.config.ApplicationID && validChannelPart(o.Target.ChatID))
	if o.Stage == "lark_bot_missing" && (c == nil || c.config.Source != SpaceSourceLark) {
		return ErrPermissionDenied
	}
	if !valid || (o.Stage == channelwire.ObservationInboundRetry || o.Stage == channelwire.ObservationInboundAdvance) && c.config.Source != SpaceSourceTelegram {
		return ErrPermissionDenied
	}
	if o.Stage == "connected" && o.CanReadAll != nil {
		v := *o.CanReadAll
		c.diagnostic.CanReadAll = &v
	}
	c.lastSeen = time.Now()
	c.recordObservation(o.Target.ChatID, o.Stage, o.Count)
	return nil
}
