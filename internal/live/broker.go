package live

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const Channel = "seathold:inventory"

type Broker struct {
	mu          sync.Mutex
	subscribers map[chan string]struct{}
}

func NewBroker() *Broker {
	return &Broker{subscribers: make(map[chan string]struct{})}
}

func (b *Broker) Subscribe() (<-chan string, func()) {
	updates := make(chan string, 8)
	b.mu.Lock()
	b.subscribers[updates] = struct{}{}
	b.mu.Unlock()
	return updates, func() {
		b.mu.Lock()
		delete(b.subscribers, updates)
		b.mu.Unlock()
	}
}

func (b *Broker) invalidated(showID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for updates := range b.subscribers {
		select {
		case updates <- showID:
		default:
			// Slow clients eventually refresh from the authoritative board.
		}
	}
}

func (b *Broker) Listen(ctx context.Context, client *redis.Client) {
	subscription := client.Subscribe(ctx, Channel)
	defer subscription.Close()
	messages := subscription.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-messages:
			if !ok {
				return
			}
			b.invalidated(event.Payload)
		}
	}
}

func Publish(client *redis.Client, showID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()
	if err := client.Publish(ctx, Channel, showID).Err(); err != nil {
		slog.Warn("availability event delayed", "showing", showID, "error", err)
	}
}
