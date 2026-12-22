// Package logstore owns where call logs live. PostgreSQL keeps the legacy
// usage_logs table as the zero-configuration default; a ClickHouse URL moves
// the log table to ClickHouse and enables an in-process batch writer. Billing
// state (wallets, allowances and wallet transactions) always stays in the
// main PostgreSQL transaction and never depends on this store.
package logstore

import (
	"errors"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
)

type Dialect string

const (
	DialectPostgres   Dialect = "postgres"
	DialectClickHouse Dialect = "clickhouse"
)

var (
	ErrClosed    = errors.New("log store is closed")
	ErrQueueFull = errors.New("log store queue is full")
)

// Options controls the ClickHouse batch writer. The PostgreSQL fallback writes
// synchronously so existing deployments and tests observe rows immediately.
type Options struct {
	FlushBatch    int
	FlushInterval time.Duration
	QueueSize     int
	// Retries is the number of extra attempts after the first failed batch
	// write. Zero means one attempt total.
	Retries    int
	RetryDelay time.Duration
}

func (o Options) withDefaults() Options {
	if o.FlushBatch <= 0 {
		o.FlushBatch = 200
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = time.Second
	}
	if o.QueueSize <= 0 {
		o.QueueSize = 10000
	}
	if o.Retries < 0 {
		o.Retries = 0
	}
	if o.RetryDelay <= 0 {
		o.RetryDelay = 100 * time.Millisecond
	}
	return o
}

type Store struct {
	db      *gorm.DB
	dialect Dialect
	sink    func([]*model.UsageLog) error
	async   bool
	opts    Options

	queue chan *model.UsageLog
	stop  chan struct{}
	done  chan struct{}

	mu        sync.RWMutex
	closed    bool
	closeOnce sync.Once
	closeErr  error
	closeDB   func() error

	dropped atomic.Int64
}

// NewPostgres wraps the main database as the synchronous log store.
func NewPostgres(db *gorm.DB) *Store {
	s := &Store{db: db, dialect: DialectPostgres}
	s.sink = func(logs []*model.UsageLog) error {
		return db.Create(logs).Error
	}
	return s
}

// Open selects the log backend. An empty URL keeps usage_logs in PostgreSQL;
// otherwise the URL must point at ClickHouse.
func Open(logURL string, fallback *gorm.DB, opts Options) (*Store, error) {
	csn := strings.TrimSpace(logURL)
	if csn == "" {
		return NewPostgres(fallback), nil
	}
	return openClickHouse(csn, opts.withDefaults())
}

func newAsyncStore(db *gorm.DB, dialect Dialect, sink func([]*model.UsageLog) error, opts Options, closeDB func() error) *Store {
	opts = opts.withDefaults()
	s := &Store{
		db:      db,
		dialect: dialect,
		sink:    sink,
		async:   true,
		opts:    opts,
		queue:   make(chan *model.UsageLog, opts.QueueSize),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		closeDB: closeDB,
	}
	go s.run()
	return s
}

// DB returns the database that holds usage_logs for read queries.
func (s *Store) DB() *gorm.DB {
	if s == nil {
		return nil
	}
	return s.db
}

// Dialect reports the SQL flavour used by DB.
func (s *Store) Dialect() Dialect {
	if s == nil {
		return DialectPostgres
	}
	return s.dialect
}

// Write stores one call log. For ClickHouse it enqueues the entry and returns
// immediately; a full queue drops the entry so request handling and billing are
// never blocked by log backpressure. The entry's ID and RequestID are already
// fixed by the caller, so a retried batch is idempotent under ReplacingMergeTree.
func (s *Store) Write(entry *model.UsageLog) error {
	if s == nil || entry == nil {
		return nil
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrClosed
	}
	if !s.async {
		return s.sink([]*model.UsageLog{entry})
	}
	select {
	case s.queue <- entry:
		return nil
	default:
		if dropped := s.dropped.Add(1); dropped == 1 || dropped%100 == 0 {
			log.Printf("logstore: queue full, dropped %d usage logs so far", dropped)
		}
		return ErrQueueFull
	}
}

func (s *Store) run() {
	defer close(s.done)
	batch := make([]*model.UsageLog, 0, s.opts.FlushBatch)
	timer := time.NewTimer(s.opts.FlushInterval)
	defer timer.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		s.flushBatch(batch)
		batch = batch[:0]
	}
	resetTimer := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(s.opts.FlushInterval)
	}

	for {
		select {
		case entry := <-s.queue:
			batch = append(batch, entry)
			if len(batch) >= s.opts.FlushBatch {
				flush()
				resetTimer()
			}
		case <-timer.C:
			flush()
			resetTimer()
		case <-s.stop:
			for {
				select {
				case entry := <-s.queue:
					batch = append(batch, entry)
					if len(batch) >= s.opts.FlushBatch {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

func (s *Store) flushBatch(batch []*model.UsageLog) {
	attempts := 1 + max(s.opts.Retries, 0)
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			time.Sleep(s.opts.RetryDelay * time.Duration(attempt))
		}
		if err = s.sink(batch); err == nil {
			return
		}
	}
	log.Printf("logstore: dropping %d usage logs after %d attempt(s): %v", len(batch), attempts, err)
}

// Close flushes queued logs and releases the ClickHouse connection owned by
// the store. The main PostgreSQL connection is owned by the caller.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		if s.async {
			close(s.stop)
			<-s.done
		}
		if s.closeDB != nil {
			s.closeErr = s.closeDB()
		}
	})
	return s.closeErr
}
