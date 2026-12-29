// Package webhooks sends events to the URLs that subscribe to them.
//
// The Sender is an event consumer that only adds each event to a queue in the
// database, once per webhook that wants it. It works through the queue on its
// own, one request at a time per webhook, so a slow or failing receiver delays
// neither the events nor the other webhooks. The queue is also the delivery
// log.
package webhooks

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// AllEvents as an event type stands for every type.
const AllEvents = "*"

// The type and id of the sample event that Test sends. Real ids start at 1.
const (
	testEventType = "webhook.test"
	testEventID   = "0"
)

// Name implements events.Consumer.
func (s *Sender) Name() string { return "webhooks" }

// Handle implements events.Consumer: it queues the event for every webhook
// that wants it.
func (s *Sender) Handle(ctx context.Context, e api.Event) error {
	// Most events may have no takers. Finding that out needs no write lock.
	if ids, err := takers(ctx, s.store.Queries, e); err != nil || len(ids) == 0 {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encoding the event: %w", err)
	}
	err = s.store.Tx(ctx, func(q *storage.Queries) error {
		ids, err := takers(ctx, q, e)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := q.QueueDelivery(ctx, db.QueueDeliveryParams{
				WebhookID: id, EventID: e.Id, EventType: string(e.Type), Body: string(body), Now: storage.Now(),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("queueing the event: %w", err)
	}
	s.Wake()
	return nil
}

// takers returns the ids of the webhooks that want an event.
func takers(ctx context.Context, q *storage.Queries, e api.Event) ([]int64, error) {
	hooks, err := q.ListWebhooks(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the webhooks: %w", err)
	}
	var ids []int64
	for _, w := range hooks {
		ok, err := wants(w, e)
		if err != nil {
			return nil, err
		}
		if ok {
			ids = append(ids, w.ID)
		}
	}
	return ids, nil
}

func wants(w db.Webhook, e api.Event) (bool, error) {
	if !w.Enabled || w.Project != "" && (e.Project == nil || *e.Project != w.Project) {
		return false, nil
	}
	if id, err := strconv.ParseInt(e.Id, 10, 64); err != nil || id <= w.AfterEvent {
		return false, err
	}
	types, err := EventTypes(w)
	if err != nil {
		return false, err
	}
	if !slices.Contains(types, AllEvents) && !slices.Contains(types, string(e.Type)) {
		return false, nil
	}
	if w.ToColumn == "" || e.Type != api.TicketMoved {
		return true, nil
	}
	move, err := e.Data.AsTicketMovedData()
	if err != nil {
		return false, fmt.Errorf("decoding a %s event", e.Type)
	}
	return move.To == w.ToColumn && move.From != move.To, nil
}

// EventTypes are the event types a webhook is for.
func EventTypes(w db.Webhook) ([]string, error) {
	types := []string{}
	if err := json.Unmarshal([]byte(w.EventTypes), &types); err != nil {
		return nil, fmt.Errorf("decoding the event types of webhook %d: %w", w.ID, err)
	}
	return types, nil
}

// Headers are a webhook's extra request headers. The values are secret.
func Headers(w db.Webhook) (map[string]string, error) {
	headers := map[string]string{}
	if json.Unmarshal([]byte(w.Headers), &headers) != nil {
		return nil, fmt.Errorf("the headers of webhook %d can't be decoded", w.ID)
	}
	return headers, nil
}
