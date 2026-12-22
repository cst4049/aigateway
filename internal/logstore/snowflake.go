package logstore

import (
	"crypto/rand"
	"encoding/binary"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Snowflake layout is 53 bits so the numeric id survives JSON parsing in
// JavaScript without precision loss:
//
//	40 bits milliseconds since 2024-01-01 UTC | 4 bits node | 9 bits sequence
//
// One node emits up to 512 ids per millisecond. If a burst exhausts the
// sequence the logical clock advances to the next millisecond instead of
// blocking the request path.
const (
	snowflakeEpochMillis int64 = 1704067200000 // 2024-01-01T00:00:00Z
	snowflakeTimeBits          = 40
	snowflakeNodeBits          = 4
	snowflakeSeqBits           = 9
	snowflakeMaxNode           = (1 << snowflakeNodeBits) - 1
	snowflakeMaxSequence       = (1 << snowflakeSeqBits) - 1
	snowflakeMaxTime           = (1 << snowflakeTimeBits) - 1
	snowflakeNodeShift         = snowflakeSeqBits
	snowflakeTimeShift         = snowflakeNodeBits + snowflakeSeqBits
)

// Snowflake generates numeric request ids. Its node id must be unique among
// gateway instances sharing one database.
type Snowflake struct {
	mu         sync.Mutex
	node       int64
	lastMillis int64
	sequence   int64
	now        func() time.Time
}

func NewSnowflake(nodeID uint8) *Snowflake {
	g := &Snowflake{
		node: int64(nodeID) & snowflakeMaxNode,
		now:  time.Now,
	}
	g.lastMillis = g.now().UnixMilli()
	g.sequence = initialSequence()
	return g
}

func initialSequence() int64 {
	var raw [2]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return 0
	}
	return int64(binary.BigEndian.Uint16(raw[:])) & snowflakeMaxSequence
}

// Next returns the next strictly increasing id.
func (g *Snowflake) Next() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now().UnixMilli()
	if now < g.lastMillis {
		now = g.lastMillis
	}
	if now == g.lastMillis {
		g.sequence++
		if g.sequence > snowflakeMaxSequence {
			g.lastMillis++
			g.sequence = 0
			now = g.lastMillis
		}
	} else {
		g.lastMillis = now
		g.sequence = 0
	}
	elapsed := now - snowflakeEpochMillis
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > snowflakeMaxTime {
		elapsed = snowflakeMaxTime
	}
	return elapsed<<snowflakeTimeShift | g.node<<snowflakeNodeShift | g.sequence
}

var (
	defaultSnowflakeMu sync.RWMutex
	defaultSnowflake   = NewSnowflake(0)
)

// SetSnowflakeNodeID replaces the process-wide generator when the configured
// node id changes. Calling it repeatedly with the same id is a no-op so tests
// do not reset sequence state.
func SetSnowflakeNodeID(nodeID uint8) {
	node := int64(nodeID) & snowflakeMaxNode
	defaultSnowflakeMu.RLock()
	current := defaultSnowflake
	defaultSnowflakeMu.RUnlock()
	current.mu.Lock()
	same := current.node == node
	current.mu.Unlock()
	if same {
		return
	}
	defaultSnowflakeMu.Lock()
	defaultSnowflake = NewSnowflake(nodeID)
	defaultSnowflakeMu.Unlock()
}

func nextDefaultSnowflake() int64 {
	defaultSnowflakeMu.RLock()
	generator := defaultSnowflake
	defaultSnowflakeMu.RUnlock()
	return generator.Next()
}

// NextRequestID returns the numeric gateway request id as a decimal string.
func NextRequestID() string {
	return strconv.FormatInt(nextDefaultSnowflake(), 10)
}

// LogIdentity keeps the call-log primary key and RequestID aligned. A numeric
// request id (the normal case for gateway-generated snowflakes) becomes the
// log id; older non-numeric ids keep their string and receive a snowflake log
// id for compatibility. An empty id gets one snowflake shared by both fields.
func LogIdentity(requestID string) (int64, string) {
	requestID = strings.TrimSpace(requestID)
	if requestID != "" {
		if id, err := strconv.ParseInt(requestID, 10, 64); err == nil && id > 0 {
			return id, requestID
		}
	}
	id := nextDefaultSnowflake()
	if requestID == "" {
		return id, strconv.FormatInt(id, 10)
	}
	return id, requestID
}
