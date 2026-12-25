package cache

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	trafficLimitPrefix = "org-portal:traffic-limit:"
	trafficLimitTTL    = 5 * time.Minute
)

// TrafficLimit is the stored tenant, account or API-key override for one
// entity. Null means the entity inherits the limit above it, zero blocks
// calls, positive caps. PostgreSQL stays the source of truth; Redis only
// shortens the per-call read path.
type TrafficLimit struct {
	RPM *int `json:"rpm"`
	TPM *int `json:"tpm"`
}

// TrafficLimitCache caches explicit RPM/TPM overrides in Redis.
type TrafficLimitCache struct {
	client *redis.Client
}

// NewTrafficLimitCache creates a Redis-backed limit cache. An empty or invalid
// address disables caching and every lookup falls back to PostgreSQL.
func NewTrafficLimitCache(addr string) *TrafficLimitCache {
	client := newRedisClient(addr)
	if client == nil {
		return nil
	}
	return &TrafficLimitCache{client: client}
}

func tokenTrafficLimitKey(tokenID int64) string {
	return trafficLimitPrefix + "token:" + strconv.FormatInt(tokenID, 10)
}

func userTrafficLimitKey(orgID, userID int64) string {
	return trafficLimitPrefix + "user:" + strconv.FormatInt(orgID, 10) + ":" + strconv.FormatInt(userID, 10)
}

func orgTrafficLimitKey(orgID int64) string {
	return trafficLimitPrefix + "org:" + strconv.FormatInt(orgID, 10)
}

func (c *TrafficLimitCache) get(key string) (TrafficLimit, bool) {
	if c == nil || c.client == nil {
		return TrafficLimit{}, false
	}
	raw, err := c.client.Get(context.Background(), key).Result()
	if err != nil {
		return TrafficLimit{}, false
	}
	var limit TrafficLimit
	if json.Unmarshal([]byte(raw), &limit) != nil {
		return TrafficLimit{}, false
	}
	return limit, true
}

func (c *TrafficLimitCache) set(key string, limit TrafficLimit) {
	if c == nil || c.client == nil {
		return
	}
	raw, err := json.Marshal(limit)
	if err != nil {
		return
	}
	_ = c.client.Set(context.Background(), key, raw, trafficLimitTTL).Err()
}

func (c *TrafficLimitCache) invalidate(key string) {
	if c == nil || c.client == nil {
		return
	}
	_ = c.client.Del(context.Background(), key).Err()
}

func (c *TrafficLimitCache) GetToken(tokenID int64) (TrafficLimit, bool) {
	return c.get(tokenTrafficLimitKey(tokenID))
}

func (c *TrafficLimitCache) SetToken(tokenID int64, limit TrafficLimit) {
	c.set(tokenTrafficLimitKey(tokenID), limit)
}

func (c *TrafficLimitCache) InvalidateToken(tokenID int64) {
	c.invalidate(tokenTrafficLimitKey(tokenID))
}

func (c *TrafficLimitCache) GetUser(orgID, userID int64) (TrafficLimit, bool) {
	return c.get(userTrafficLimitKey(orgID, userID))
}

func (c *TrafficLimitCache) SetUser(orgID, userID int64, limit TrafficLimit) {
	c.set(userTrafficLimitKey(orgID, userID), limit)
}

func (c *TrafficLimitCache) InvalidateUser(orgID, userID int64) {
	c.invalidate(userTrafficLimitKey(orgID, userID))
}

func (c *TrafficLimitCache) GetOrg(orgID int64) (TrafficLimit, bool) {
	return c.get(orgTrafficLimitKey(orgID))
}

func (c *TrafficLimitCache) SetOrg(orgID int64, limit TrafficLimit) {
	c.set(orgTrafficLimitKey(orgID), limit)
}

func (c *TrafficLimitCache) InvalidateOrg(orgID int64) {
	c.invalidate(orgTrafficLimitKey(orgID))
}
