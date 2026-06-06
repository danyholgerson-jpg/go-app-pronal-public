package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

const queueKey = "queue:jobs"

// Job represents a unit of work in the async job queue.
type Job struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Payload    json.RawMessage `json:"payload"`
	CreatedAt  time.Time       `json:"created_at"`
	Retries    int             `json:"retries"`
	MaxRetries int             `json:"max_retries"`
}

// Queue wraps a Redis client to provide a simple FIFO job queue.
type Queue struct {
	client *redis.Client
}

// NewQueue creates a new Queue backed by the given Redis client.
func NewQueue(client *redis.Client) *Queue {
	return &Queue{client: client}
}

// Enqueue serialises the payload and pushes a job onto the queue (LPUSH).
func (q *Queue) Enqueue(ctx context.Context, jobType string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("queue marshal payload: %w", err)
	}
	job := Job{
		ID:         fmt.Sprintf("%s:%d", jobType, time.Now().UnixNano()),
		Type:       jobType,
		Payload:    data,
		CreatedAt:  time.Now(),
		MaxRetries: 3,
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("queue marshal job: %w", err)
	}
	return q.client.LPush(ctx, queueKey, raw).Err()
}

// Dequeue blocks up to timeout waiting for a job (BRPOP), then returns it.
func (q *Queue) Dequeue(ctx context.Context, timeout time.Duration) (*Job, error) {
	result, err := q.client.BRPop(ctx, timeout, queueKey).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, fmt.Errorf("queue brpop: %w", err)
	}
	// result is [key, value]
	if len(result) < 2 {
		return nil, nil
	}
	var job Job
	if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
		return nil, fmt.Errorf("queue unmarshal job: %w", err)
	}
	return &job, nil
}
