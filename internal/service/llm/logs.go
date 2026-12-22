package llm

import (
	"log"

	"org-portal/internal/logstore"
	"org-portal/internal/model"

	"gorm.io/gorm"
)

// logQuery starts a query against the configured usage_logs database.
func (s *Service) logQuery() *gorm.DB {
	return s.logs.DB().Model(&model.UsageLog{})
}

func (s *Service) isClickHouseLogs() bool {
	return s.logs.Dialect() == logstore.DialectClickHouse
}

// writeUsageLog submits a call log to the configured store. Billing has
// already committed by the time callers reach here; a log failure is recorded
// but never turns a successful charge into a billing failure.
func (s *Service) writeUsageLog(entry *model.UsageLog) error {
	if s.logs == nil || entry == nil {
		return nil
	}
	if err := s.logs.Write(entry); err != nil {
		log.Printf("usage log write failed (id=%d request_id=%s): %v", entry.ID, entry.RequestID, err)
		return err
	}
	return nil
}
