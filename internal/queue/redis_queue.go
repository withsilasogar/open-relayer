package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Queue provides a simple Redis-backed FIFO queue using LPUSH/BRPOP.
type Queue struct {
	client *redis.Client
}

func NewQueue(client *redis.Client) *Queue {
	return &Queue{client: client}
}

// Enqueue pushes a payload onto the named queue.
func (q *Queue) Enqueue(ctx context.Context, queueName string, payload []byte) error {
	if err := q.client.LPush(ctx, queueName, payload).Err(); err != nil {
		return fmt.Errorf("enqueue to %s: %w", queueName, err)
	}
	return nil
}

// Dequeue blocks until a payload is available on the named queue, or timeout elapses.
// Returns nil payload on timeout.
func (q *Queue) Dequeue(ctx context.Context, queueName string, timeout time.Duration) ([]byte, error) {
	result, err := q.client.BRPop(ctx, timeout, queueName).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil // timeout
		}
		return nil, fmt.Errorf("dequeue from %s: %w", queueName, err)
	}

	// BRPop returns [key, value]
	if len(result) < 2 {
		return nil, nil
	}

	return []byte(result[1]), nil
}

// Length returns the current length of the named queue.
func (q *Queue) Length(ctx context.Context, queueName string) (int64, error) {
	return q.client.LLen(ctx, queueName).Result()
}

// QueueName returns the standard queue name for a chain.
func QueueName(chainName string) string {
	return fmt.Sprintf("relay:%s", chainName)
}
