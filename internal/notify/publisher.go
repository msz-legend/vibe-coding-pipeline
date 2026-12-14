package notify

import (
	"context"
	"sync"

	"taskservice/internal/domain"
)

// Publisher is the only seam between the task module and the (external) MQ.
type Publisher interface {
	Publish(ctx context.Context, msg domain.NotificationMessage) error
}

// InMemoryPublisher records pushed messages for inspection (dev endpoint + tests).
type InMemoryPublisher struct {
	mu   sync.Mutex
	msgs []domain.NotificationMessage
}

func (p *InMemoryPublisher) Publish(_ context.Context, msg domain.NotificationMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.msgs = append(p.msgs, msg)
	return nil
}

func (p *InMemoryPublisher) List() []domain.NotificationMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]domain.NotificationMessage, len(p.msgs))
	copy(out, p.msgs)
	return out
}
