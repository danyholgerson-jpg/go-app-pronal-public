package middleware

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// SessionStore defines the interface for session storage backends.
// Implementations can be in-memory (sync.Map) or Redis-backed.
type SessionStore interface {
	// Get retrieves a session entry. Returns nil if not found.
	Get(ctx context.Context, sessionID string) (*sessionEntry, error)
	// Set stores a session entry with the given TTL.
	Set(ctx context.Context, sessionID string, entry *sessionEntry, ttl time.Duration) error
	// Delete removes a session entry.
	Delete(ctx context.Context, sessionID string) error
	// DeleteAll removes all session entries from the store.
	DeleteAll(ctx context.Context) error
	// CleanupExpired removes expired session entries (no-op for Redis, TTL handles it).
	CleanupExpired(ctx context.Context, maxAge time.Duration) error
}

// MemorySessionStore implements SessionStore using sync.Map (in-memory).
type MemorySessionStore struct {
	store sync.Map
}

// NewMemorySessionStore creates a new in-memory session store.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{}
}

// Get retrieves a session entry from memory.
func (m *MemorySessionStore) Get(_ context.Context, sessionID string) (*sessionEntry, error) {
	v, ok := m.store.Load(sessionID)
	if !ok {
		return nil, nil
	}
	entry, ok := v.(*sessionEntry)
	if !ok {
		return nil, nil
	}
	// Check if expired (defensive — cleanup goroutine handles bulk removal)
	if time.Now().After(entry.CreatedAt.Add(sessionMaxAge)) {
		m.store.Delete(sessionID)
		return nil, nil
	}
	return entry, nil
}

// Set stores a session entry in memory.
func (m *MemorySessionStore) Set(_ context.Context, sessionID string, entry *sessionEntry, _ time.Duration) error {
	m.store.Store(sessionID, entry)
	return nil
}

// Delete removes a session entry from memory.
func (m *MemorySessionStore) Delete(_ context.Context, sessionID string) error {
	m.store.Delete(sessionID)
	return nil
}

// DeleteAll removes all session entries from memory.
func (m *MemorySessionStore) DeleteAll(_ context.Context) error {
	m.store = sync.Map{}
	return nil
}

// CleanupExpired removes expired entries from memory.
func (m *MemorySessionStore) CleanupExpired(_ context.Context, maxAge time.Duration) error {
	cutoff := time.Now().Add(-maxAge)
	m.store.Range(func(key, value interface{}) bool {
		if entry, ok := value.(*sessionEntry); ok && entry.CreatedAt.Before(cutoff) {
			m.store.Delete(key)
		}
		return true
	})
	return nil
}

// RedisSessionStore implements SessionStore using Redis.
type RedisSessionStore struct {
	client interface {
		Get(ctx context.Context, key string) (string, error)
		Set(ctx context.Context, key string, value interface{}, ttl time.Duration) (string, error)
		Del(ctx context.Context, keys ...string) (int64, error)
		Keys(ctx context.Context, pattern string) ([]string, error)
	}
}

// NewRedisSessionStore creates a new Redis-backed session store.
func NewRedisSessionStore(redisURL string) (*RedisSessionStore, error) {
	opts, err := redisParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("redis: parse url: %w", err)
	}

	client := newRedisClient(opts)
	if err := client.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("redis: ping: %w", err)
	}

	return &RedisSessionStore{client: client}, nil
}

const redisSessionKeyPrefix = "session:"

// Get retrieves a session entry from Redis.
func (r *RedisSessionStore) Get(ctx context.Context, sessionID string) (*sessionEntry, error) {
	data, err := r.client.Get(ctx, redisSessionKeyPrefix+sessionID)
	if err != nil {
		if err.Error() == "redis: nil" {
			return nil, nil
		}
		return nil, fmt.Errorf("redis get: %w", err)
	}
	var entry sessionEntry
	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		return nil, fmt.Errorf("redis unmarshal: %w", err)
	}
	return &entry, nil
}

// Set stores a session entry in Redis with the given TTL.
func (r *RedisSessionStore) Set(ctx context.Context, sessionID string, entry *sessionEntry, ttl time.Duration) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("redis marshal: %w", err)
	}
	if _, err := r.client.Set(ctx, redisSessionKeyPrefix+sessionID, string(data), ttl); err != nil {
		return fmt.Errorf("redis set: %w", err)
	}
	return nil
}

// Delete removes a session entry from Redis.
func (r *RedisSessionStore) Delete(ctx context.Context, sessionID string) error {
	if _, err := r.client.Del(ctx, redisSessionKeyPrefix+sessionID); err != nil {
		return fmt.Errorf("redis del: %w", err)
	}
	return nil
}

// DeleteAll removes all session entries from Redis.
func (r *RedisSessionStore) DeleteAll(ctx context.Context) error {
	keys, err := r.client.Keys(ctx, redisSessionKeyPrefix+"*")
	if err != nil {
		return fmt.Errorf("redis keys: %w", err)
	}
	if len(keys) > 0 {
		if _, err := r.client.Del(ctx, keys...); err != nil {
			return fmt.Errorf("redis del all: %w", err)
		}
	}
	return nil
}

// CleanupExpired is a no-op for Redis — TTL handles expiry automatically.
func (r *RedisSessionStore) CleanupExpired(_ context.Context, _ time.Duration) error {
	return nil
}

// -- currentStore is the active session store (set at startup) --
var currentStore SessionStore

// GetStore returns the active session store.
func GetStore() SessionStore {
	return currentStore
}

// SetStore sets the active session store (called during init).
func SetStore(s SessionStore) {
	currentStore = s
}

// RotateSessionSecret generates a new random session secret,
// invalidating all existing session cookies (HMAC mismatch).
func RotateSessionSecret() {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		slog.Warn("session: RotateSessionSecret rand error", "error", err)
		return
	}
	sessionSecret = b
}
