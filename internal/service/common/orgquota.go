package common

import (
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Member quota counters are lazy: each member row carries the day and month
// its counters belong to, and the first charge or settlement that touches the
// member after a period boundary clears the stale counters. There is no
// organization-level reset configuration to turn on or off.

// ResetMemberQuotaPeriods clears a member's stale daily and monthly counters
// outside a transaction. It re-reads nothing: the caller passes the row it
// loaded, and the update only fires when a label is actually stale.
func ResetMemberQuotaPeriods(db *gorm.DB, member *model.OrganizationMember, now time.Time) error {
	return resetMemberQuotaPeriods(db, member, now)
}

// ResetMemberQuotaPeriodsTx is the variant for a member row locked inside an
// existing transaction, so a reset can never race a concurrent settlement.
func ResetMemberQuotaPeriodsTx(tx *gorm.DB, member *model.OrganizationMember, now time.Time) error {
	return resetMemberQuotaPeriods(tx, member, now)
}

func resetMemberQuotaPeriods(db *gorm.DB, member *model.OrganizationMember, now time.Time) error {
	if member == nil {
		return nil
	}
	day := now.Format(model.QuotaDayLayout)
	month := now.Format(model.QuotaMonthLayout)
	updates := map[string]any{}
	if member.DailyUsedDate != day {
		updates["daily_used_micros"] = 0
		updates["daily_used_date"] = day
	}
	if member.MonthlyUsedMonth != month {
		updates["monthly_used_micros"] = 0
		updates["monthly_used_month"] = month
	}
	if len(updates) == 0 {
		return nil
	}
	if err := db.Model(&model.OrganizationMember{}).Where("id = ?", member.ID).Updates(updates).Error; err != nil {
		return err
	}
	member.DailyUsedMicros = member.EffectiveDailyUsed(now)
	member.MonthlyUsedMicros = member.EffectiveMonthlyUsed(now)
	member.DailyUsedDate = day
	member.MonthlyUsedMonth = month
	return nil
}

// LockUser takes the user row lock used before changing account-level fields.
func LockUser(tx *gorm.DB, userID int64) error {
	var user model.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error
}
