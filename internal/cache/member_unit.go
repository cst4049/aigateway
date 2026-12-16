package cache

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	memberUnitPrefix = "org-portal:member-unit:"
	memberUnitTTL    = 5 * time.Minute
)

// MemberUnit is an active organization member's current department.
type MemberUnit struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// MemberUnitCache caches member departments in Redis. PostgreSQL stays the
// source of truth; Redis errors fall back to the database.
type MemberUnitCache struct {
	client *redis.Client
}

// NewMemberUnitCache creates a Redis-backed cache. An empty address disables
// caching, and a URL may be supplied instead of host:port.
func NewMemberUnitCache(addr string) *MemberUnitCache {
	client := newRedisClient(addr)
	if client == nil {
		return nil
	}
	return &MemberUnitCache{client: client}
}

func memberUnitKey(orgID, userID int64) string {
	return memberUnitPrefix + strconv.FormatInt(orgID, 10) + ":" + strconv.FormatInt(userID, 10)
}

// GetMany returns the cached departments for the given (organization, user)
// pairs. Missing or invalid entries are omitted.
func (c *MemberUnitCache) GetMany(pairs [][2]int64) map[[2]int64]MemberUnit {
	result := make(map[[2]int64]MemberUnit)
	if c == nil || c.client == nil || len(pairs) == 0 {
		return result
	}
	keys := make([]string, len(pairs))
	for i, pair := range pairs {
		keys[i] = memberUnitKey(pair[0], pair[1])
	}
	values, err := c.client.MGet(context.Background(), keys...).Result()
	if err != nil {
		return result
	}
	for i, value := range values {
		raw, ok := value.(string)
		if !ok || raw == "" {
			continue
		}
		var unit MemberUnit
		if json.Unmarshal([]byte(raw), &unit) == nil && unit.ID > 0 {
			result[pairs[i]] = unit
		}
	}
	return result
}

// SetMany caches the resolved departments for the given pairs.
func (c *MemberUnitCache) SetMany(items map[[2]int64]MemberUnit) {
	if c == nil || c.client == nil || len(items) == 0 {
		return
	}
	pipe := c.client.Pipeline()
	for pair, unit := range items {
		if unit.ID <= 0 {
			continue
		}
		raw, err := json.Marshal(unit)
		if err != nil {
			continue
		}
		pipe.Set(context.Background(), memberUnitKey(pair[0], pair[1]), raw, memberUnitTTL)
	}
	_, _ = pipe.Exec(context.Background())
}

// InvalidateMember drops one member's cached department.
func (c *MemberUnitCache) InvalidateMember(orgID, userID int64) {
	c.InvalidateMembers(orgID, []int64{userID})
}

// InvalidateMembers drops the cached departments of the given members.
func (c *MemberUnitCache) InvalidateMembers(orgID int64, userIDs []int64) {
	if c == nil || c.client == nil || len(userIDs) == 0 {
		return
	}
	seen := make(map[int64]struct{}, len(userIDs))
	keys := make([]string, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID <= 0 {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		keys = append(keys, memberUnitKey(orgID, userID))
	}
	if len(keys) == 0 {
		return
	}
	_ = c.client.Del(context.Background(), keys...).Err()
}
