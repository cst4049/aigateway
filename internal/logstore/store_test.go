package logstore

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"org-portal/internal/model"
)

func TestSnowflakeMonotonicAndWithinJavaScriptRange(t *testing.T) {
	fixed := int64(1704067200123)
	g := &Snowflake{
		node:       3,
		lastMillis: fixed,
		sequence:   0,
		now:        func() time.Time { return time.UnixMilli(fixed) },
	}
	var previous int64
	seen := make(map[int64]struct{}, 700)
	for i := 0; i < 700; i++ {
		id := g.Next()
		if id <= 0 {
			t.Fatalf("id %d is not positive", id)
		}
		if id > (1<<53)-1 {
			t.Fatalf("id %d exceeds JavaScript safe integer range", id)
		}
		if id <= previous {
			t.Fatalf("id %d is not greater than previous %d", id, previous)
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = struct{}{}
		previous = id
	}
}

func TestSnowflakeNodesDoNotCollide(t *testing.T) {
	now := func() time.Time { return time.UnixMilli(1704067200123) }
	a := &Snowflake{node: 0, lastMillis: 1704067200123, now: now}
	b := &Snowflake{node: 1, lastMillis: 1704067200123, now: now}
	for i := 0; i < 10; i++ {
		if a.Next() == b.Next() {
			t.Fatalf("different nodes produced the same id at step %d", i)
		}
	}
}

func TestLogIdentity(t *testing.T) {
	id, requestID := LogIdentity("123456789")
	if id != 123456789 || requestID != "123456789" {
		t.Fatalf("numeric request id not aligned: id=%d requestID=%q", id, requestID)
	}

	id, requestID = LogIdentity("req_legacy")
	if requestID != "req_legacy" || id <= 0 {
		t.Fatalf("legacy request id not preserved: id=%d requestID=%q", id, requestID)
	}

	id, requestID = LogIdentity("")
	if id <= 0 || requestID != strconv.FormatInt(id, 10) {
		t.Fatalf("empty request id did not share snowflake: id=%d requestID=%q", id, requestID)
	}
}

type recordingSink struct {
	mu        sync.Mutex
	calls     int
	failFirst int
	failAll   bool
	batches   [][]*model.UsageLog
	notify    chan int
}

func (r *recordingSink) write(logs []*model.UsageLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.notify != nil {
		select {
		case r.notify <- r.calls:
		default:
		}
	}
	if r.failAll || r.calls <= r.failFirst {
		return errors.New("sink failure")
	}
	batch := make([]*model.UsageLog, len(logs))
	copy(batch, logs)
	r.batches = append(r.batches, batch)
	return nil
}

func (r *recordingSink) snapshot() (int, [][]*model.UsageLog) {
	r.mu.Lock()
	defer r.mu.Unlock()
	batches := make([][]*model.UsageLog, len(r.batches))
	copy(batches, r.batches)
	return r.calls, batches
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestAsyncStoreFlushesByBatchSizeAndDrainsOnClose(t *testing.T) {
	sink := &recordingSink{}
	store := newAsyncStore(nil, DialectClickHouse, sink.write, Options{
		FlushBatch:    2,
		FlushInterval: time.Hour,
		QueueSize:     16,
	}, nil)
	for i := 1; i <= 5; i++ {
		entry := &model.UsageLog{ID: int64(i), RequestID: strconv.Itoa(i)}
		if err := store.Write(entry); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if entry.CreatedAt.IsZero() {
			t.Fatalf("write %d did not set created_at", i)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, batches := sink.snapshot()
	if len(batches) != 3 {
		t.Fatalf("expected batches of 2, 2, 1; got %d batches", len(batches))
	}
	if len(batches[0]) != 2 || len(batches[1]) != 2 || len(batches[2]) != 1 {
		t.Fatalf("unexpected batch sizes: %d, %d, %d", len(batches[0]), len(batches[1]), len(batches[2]))
	}
	next := int64(1)
	for _, batch := range batches {
		for _, entry := range batch {
			if entry.ID != next {
				t.Fatalf("expected id %d, got %d", next, entry.ID)
			}
			next++
		}
	}
}

func TestAsyncStoreFlushesOnInterval(t *testing.T) {
	notify := make(chan int, 4)
	sink := &recordingSink{notify: notify}
	store := newAsyncStore(nil, DialectClickHouse, sink.write, Options{
		FlushBatch:    100,
		FlushInterval: 10 * time.Millisecond,
		QueueSize:     16,
	}, nil)
	defer store.Close()
	if err := store.Write(&model.UsageLog{ID: 1, RequestID: "1"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	select {
	case <-notify:
	case <-time.After(time.Second):
		t.Fatal("interval flush did not run")
	}
	_, batches := sink.snapshot()
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("expected one batch with one entry, got %+v", batches)
	}
}

func TestAsyncStoreRetriesWithStableRow(t *testing.T) {
	sink := &recordingSink{failFirst: 2}
	store := newAsyncStore(nil, DialectClickHouse, sink.write, Options{
		FlushBatch:    1,
		FlushInterval: time.Hour,
		QueueSize:     8,
		Retries:       2,
		RetryDelay:    time.Millisecond,
	}, nil)
	entry := &model.UsageLog{ID: 42, RequestID: "42"}
	if err := store.Write(entry); err != nil {
		t.Fatalf("write: %v", err)
	}
	waitFor(t, time.Second, func() bool {
		_, batches := sink.snapshot()
		return len(batches) == 1
	})
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	calls, batches := sink.snapshot()
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("expected one stored row, got %+v", batches)
	}
	if !batches[0][0].CreatedAt.Equal(entry.CreatedAt) {
		t.Fatalf("retry changed created_at: stored=%v original=%v", batches[0][0].CreatedAt, entry.CreatedAt)
	}
}

func TestAsyncStoreDropsAfterRetriesAndCloseIsTerminal(t *testing.T) {
	notify := make(chan int, 8)
	sink := &recordingSink{failAll: true, notify: notify}
	store := newAsyncStore(nil, DialectClickHouse, sink.write, Options{
		FlushBatch:    1,
		FlushInterval: time.Hour,
		QueueSize:     8,
		Retries:       2,
		RetryDelay:    time.Millisecond,
	}, nil)
	if err := store.Write(&model.UsageLog{ID: 1, RequestID: "1"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	for i := 0; i < 3; i++ {
		select {
		case <-notify:
		case <-time.After(time.Second):
			t.Fatalf("sink attempt %d did not run", i+1)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	calls, _ := sink.snapshot()
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	if err := store.Write(&model.UsageLog{ID: 2, RequestID: "2"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed after close, got %v", err)
	}
}
