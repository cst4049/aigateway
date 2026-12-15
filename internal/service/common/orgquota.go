package common

import (
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// QuotaResetDue reports whether a monthly-reset organization has entered a new
// cycle. The flag alone decides whether the organization participates; a nil
// reset timestamp means it has never been reset and the current month's usage
// starts now.
func QuotaResetDue(org *model.Organization) bool {
	if org == nil || !org.QuotaResetMonthly {
		return false
	}
	if org.QuotaResetAt == nil {
		return true
	}
	now := time.Now()
	return org.QuotaResetAt.Year() != now.Year() || org.QuotaResetAt.Month() != now.Month()
}

// ResetMemberUsageIfDue clears the consumed part of every member allowance once
// the organization enters a new month. The organization row lock serializes
// concurrent callers and the check is repeated inside the transaction, so a
// second caller waits and then sees the reset already applied.
func ResetMemberUsageIfDue(db *gorm.DB, orgID int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			return err
		}
		return ResetMemberUsageIfDueTx(tx, &org)
	})
}

// ResetMemberUsageIfDueTx performs the reset inside an existing transaction.
func ResetMemberUsageIfDueTx(tx *gorm.DB, org *model.Organization) error {
	if !QuotaResetDue(org) {
		return nil
	}
	if err := tx.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", org.ID, model.MemberStatusActive).
		Update("used_micros", 0).Error; err != nil {
		return err
	}
	now := time.Now()
	org.QuotaResetAt = &now
	return tx.Model(&model.Organization{}).Where("id = ?", org.ID).
		Update("quota_reset_at", now).Error
}

// LockUser takes the user row lock used before changing account-level fields.
func LockUser(tx *gorm.DB, userID int64) error {
	var user model.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error
}
