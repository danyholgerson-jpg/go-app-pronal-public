package worker

import (
	"fmt"

	"github.com/go-redis/redis/v8"
)

// NewRedisClient creates a new Redis client from a URL string.
// If redisURL is empty, it defaults to localhost:6379, DB 0.
func NewRedisClient(redisURL string) (*redis.Client, error) {
	if redisURL == "" {
		return redis.NewClient(&redis.Options{Addr: "localhost:6379"}), nil
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("redis parse url: %w", err)
	}
	return redis.NewClient(opts), nil
}
