package middleware

import (
	"net/http"
	"sync"
	"time"
)

// rateLimitEntry holds the request timestamps for a single IP.
type rateLimitEntry struct {
	timestamps []time.Time
	mu         sync.Mutex
}

// rateLimiter holds per-IP sliding window entries.
type rateLimiter struct {
	entries map[string]*rateLimitEntry
	mu      sync.RWMutex
	maxReqs int
	window  time.Duration
}

// newRateLimiter creates a rate limiter with a given max requests per window.
func newRateLimiter(maxReqs int, window time.Duration) *rateLimiter {
	rl := &rateLimiter{
		entries: make(map[string]*rateLimitEntry),
		maxReqs: maxReqs,
		window:  window,
	}
	// Start periodic cleanup to avoid memory leak
	go rl.cleanup(5 * time.Minute)
	return rl
}

// allow checks if a request from the given IP is within the rate limit.
func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.RLock()
	entry, ok := rl.entries[ip]
	rl.mu.RUnlock()

	now := time.Now()

	if !ok {
		entry = &rateLimitEntry{}
		rl.mu.Lock()
		rl.entries[ip] = entry
		rl.mu.Unlock()
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()

	// Remove timestamps outside the window
	cutoff := now.Add(-rl.window)
	valid := 0
	for _, t := range entry.timestamps {
		if t.After(cutoff) {
			entry.timestamps[valid] = t
			valid++
		}
	}
	entry.timestamps = entry.timestamps[:valid]

	if len(entry.timestamps) >= rl.maxReqs {
		return false
	}

	entry.timestamps = append(entry.timestamps, now)
	return true
}

// cleanup periodically removes stale entries for IPs that are no longer active.
func (rl *rateLimiter) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-rl.window)
		rl.mu.Lock()
		for ip, entry := range rl.entries {
			entry.mu.Lock()
			lastTime := time.Time{}
			if len(entry.timestamps) > 0 {
				lastTime = entry.timestamps[len(entry.timestamps)-1]
			}
			entry.mu.Unlock()
			if lastTime.Before(cutoff) {
				delete(rl.entries, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// Pre-configured rate limiters for different endpoint types.
var (
	authRateLimiter    = newRateLimiter(10, 1*time.Minute) // 10 requests/minute for login/register
	contactRateLimiter = newRateLimiter(5, 1*time.Minute)  // 5 requests/minute for contact form
	apiRateLimiter     = newRateLimiter(60, 1*time.Minute) // 60 requests/minute for general API
	cronRateLimiter    = newRateLimiter(20, 1*time.Minute) // 20 requests/minute for cron triggers
)

// clientIP extracts the client IP from the request, respecting proxies.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the first IP in X-Forwarded-For
		for i := 0; i < len(xff); i++ {
			if xff[i] == ',' {
				return xff[:i]
			}
		}
		return xff
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	// Strip port from RemoteAddr
	addr := r.RemoteAddr
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[:i]
		}
	}
	return addr
}

// RateLimitAuth limits authentication endpoints (login, register).
func RateLimitAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !authRateLimiter.allow(ip) {
			http.Error(w, `{"error":"Too many requests. Please try again later."}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RateLimitContact limits contact form submissions.
func RateLimitContact(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !contactRateLimiter.allow(ip) {
			http.Error(w, `{"error":"Too many messages. Please try again later."}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RateLimitAPI limits general API endpoints.
func RateLimitAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !apiRateLimiter.allow(ip) {
			http.Error(w, `{"error":"Too many requests. Please try again later."}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RateLimitCron limits cron trigger endpoints.
func RateLimitCron(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !cronRateLimiter.allow(ip) {
			http.Error(w, `{"error":"Too many requests."}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
