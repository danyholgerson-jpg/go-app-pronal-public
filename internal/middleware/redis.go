package middleware

import (
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// redisClientWrapper wraps *redis.Client to provide the simple interface
// that RedisSessionStore needs.
type redisClientWrapper struct {
	client *redis.Client
}

func (w *redisClientWrapper) Get(ctx context.Context, key string) (string, error) {
	val, err := w.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", fmt.Errorf("redis: nil")
	}
	return val, err
}

func (w *redisClientWrapper) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) (string, error) {
	return w.client.Set(ctx, key, value, ttl).Result()
}

func (w *redisClientWrapper) Del(ctx context.Context, keys ...string) (int64, error) {
	return w.client.Del(ctx, keys...).Result()
}

func (w *redisClientWrapper) Keys(ctx context.Context, pattern string) ([]string, error) {
	return w.client.Keys(ctx, pattern).Result()
}

func (w *redisClientWrapper) Ping(ctx context.Context) error {
	return w.client.Ping(ctx).Err()
}

// redisParseURL parses a Redis URL into options using go-redis.
func redisParseURL(redisURL string) (*redis.Options, error) {
	if redisURL == "" {
		// Default to localhost:6379, DB 0
		return &redis.Options{Addr: "localhost:6379"}, nil
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("redis parse url: %w", err)
	}
	return opts, nil
}

// newRedisClient creates a new Redis client from options.
func newRedisClient(opts *redis.Options) *redisClientWrapper {
	return &redisClientWrapper{
		client: redis.NewClient(opts),
	}
}
