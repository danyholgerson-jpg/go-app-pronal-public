package middleware

import (
	"sync"
	"time"
)

// CacheItem holds a cached response.
type CacheItem struct {
	Data      []byte
	Object    interface{}
	ExpiresAt time.Time
}

// Cache is a simple in-memory cache for API responses.
type Cache struct {
	mu              sync.RWMutex
	items           map[string]*CacheItem
	defaultTTL      time.Duration
	cleanupInterval time.Duration
}

// NewCache creates a new cache with the given default TTL and cleanup interval.
func NewCache(defaultTTL, cleanupInterval time.Duration) *Cache {
	c := &Cache{
		items:           make(map[string]*CacheItem),
		defaultTTL:      defaultTTL,
		cleanupInterval: cleanupInterval,
	}
	go c.cleanupLoop()
	return c
}

// Get returns cached data for a key, or nil if not found or expired.
func (c *Cache) Get(key string) []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()

	item, ok := c.items[key]
	if !ok {
		return nil
	}
	if time.Now().After(item.ExpiresAt) {
		return nil
	}
	return item.Data
}

// GetObject returns cached data as an interface{}, or nil if not found.
func (c *Cache) GetObject(key string) interface{} {
	c.mu.RLock()
	defer c.mu.RUnlock()

	item, ok := c.items[key]
	if !ok {
		return nil
	}
	if time.Now().After(item.ExpiresAt) {
		return nil
	}
	return item.Object
}

// Set stores data in the cache with the default TTL.
func (c *Cache) Set(key string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.items[key] = &CacheItem{
		Data:      data,
		ExpiresAt: time.Now().Add(c.defaultTTL),
	}
}

// SetObject stores an arbitrary object in the cache with the default TTL.
func (c *Cache) SetObject(key string, obj interface{}) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.items[key] = &CacheItem{
		Object:    obj,
		ExpiresAt: time.Now().Add(c.defaultTTL),
	}
}

// SetWithTTL stores data with a custom TTL.
func (c *Cache) SetWithTTL(key string, data []byte, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.items[key] = &CacheItem{
		Data:      data,
		ExpiresAt: time.Now().Add(ttl),
	}
}

// Invalidate removes a key from the cache.
func (c *Cache) Invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, key)
}

// InvalidatePrefix removes all keys with the given prefix.
func (c *Cache) InvalidatePrefix(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.items {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(c.items, k)
		}
	}
}

// cleanupLoop periodically removes expired items.
func (c *Cache) cleanupLoop() {
	ticker := time.NewTicker(c.cleanupInterval)
	for range ticker.C {
		c.mu.Lock()
		now := time.Now()
		for k, item := range c.items {
			if now.After(item.ExpiresAt) {
				delete(c.items, k)
			}
		}
		c.mu.Unlock()
	}
}
