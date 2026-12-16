package cache

import (
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// newRedisClient parses a host:port address or a redis:// URL. An empty or
// invalid address disables the caller instead of failing startup.
func newRedisClient(addr string) *redis.Client {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	options := &redis.Options{
		Addr:         addr,
		DialTimeout:  500 * time.Millisecond,
		ReadTimeout:  500 * time.Millisecond,
		WriteTimeout: 500 * time.Millisecond,
		MaxRetries:   -1,
	}
	if strings.Contains(addr, "://") {
		parsed, err := redis.ParseURL(addr)
		if err != nil {
			return nil
		}
		parsed.DialTimeout = options.DialTimeout
		parsed.ReadTimeout = options.ReadTimeout
		parsed.WriteTimeout = options.WriteTimeout
		parsed.MaxRetries = options.MaxRetries
		options = parsed
	}
	return redis.NewClient(options)
}
