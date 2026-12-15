package service

import (
	"org-portal/internal/service/org"

	"gorm.io/gorm"
)

// Organization console: membership, departments and invites.
type OrgService = org.Service

var (
	NewOrgService = org.New

	ErrNotMember     = org.ErrNotMember
	ErrAlreadyMember = org.ErrAlreadyMember
	ErrInviteInvalid = org.ErrInviteInvalid
	ErrUnitNotFound  = org.ErrUnitNotFound
	ErrUnitNotEmpty  = org.ErrUnitNotEmpty
	ErrUnitHasAdmin  = org.ErrUnitHasAdmin
	ErrUnitCodeLimit = org.ErrUnitCodeLimit
	ErrOwnerRequired = org.ErrOwnerRequired
)

func ActiveOrgCount(tx *gorm.DB, userID int64) (int64, error) {
	return org.ActiveOrgCount(tx, userID)
}
