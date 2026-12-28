package llm

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// maxVoucherBytes bounds an uploaded payment proof. The data URL grows by
// roughly a third when base64 encoded and still fits the 1 MB request limit.
const maxVoucherBytes = 512 << 10

// RechargeInput is a staff top-up. The voucher is an optional data URL holding
// a PNG, JPEG or WebP image; it is stored with the transaction as audit proof.
type RechargeInput struct {
	AmountMicros int64  `json:"amount_micros"`
	Note         string `json:"note"`
	Voucher      string `json:"voucher"`
	VoucherName  string `json:"voucher_name"`
}

// WalletRecordView is one wallet transaction shown in the recharge history.
type WalletRecordView struct {
	ID                 int64  `json:"id"`
	OwnerType          string `json:"owner_type"`
	OwnerID            int64  `json:"owner_id"`
	AmountMicros       int64  `json:"amount_micros"`
	BalanceAfterMicros int64  `json:"balance_after_micros"`
	Kind               string `json:"kind"`
	// Channel names the payment channel of a self-service top-up: wechat or
	// alipay. Admin recharges leave it empty.
	Channel     string    `json:"channel,omitempty"`
	Note        string    `json:"note"`
	VoucherName string    `json:"voucher_name,omitempty"`
	HasVoucher  bool      `json:"has_voucher"`
	CreatedBy   int64     `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// attachChannels fills the payment channel of self-service top-ups, whose
// notes carry the payment order number. Rows of other kinds are untouched.
func attachChannels(db *gorm.DB, records []WalletRecordView) {
	orderNos := make([]string, 0, len(records))
	for _, record := range records {
		if record.Kind == model.WalletKindTopup && record.Note != "" {
			orderNos = append(orderNos, record.Note)
		}
	}
	if len(orderNos) == 0 {
		return
	}
	var orders []model.PaymentOrder
	if err := db.Select("payment_no", "channel").
		Where("payment_no IN ?", orderNos).Find(&orders).Error; err != nil {
		return
	}
	channels := make(map[string]string, len(orders))
	for _, order := range orders {
		channels[order.PaymentNo] = order.Channel
	}
	for i := range records {
		if records[i].Kind == model.WalletKindTopup {
			records[i].Channel = channels[records[i].Note]
		}
	}
}

type voucherPayload struct {
	mime string
	name string
	data []byte
}

func invalidVoucherError() error {
	return common.NewFieldError(400, "invalid_voucher", "The voucher must be a PNG, JPEG or WebP image of at most 512 KB", map[string]string{"voucher": "Upload a smaller image"})
}

func parseVoucher(dataURL, name string) (*voucherPayload, error) {
	dataURL = strings.TrimSpace(dataURL)
	if dataURL == "" {
		return nil, nil
	}
	header, encoded, ok := strings.Cut(dataURL, ",")
	if !ok || !strings.HasPrefix(header, "data:") {
		return nil, invalidVoucherError()
	}
	mime, _, _ := strings.Cut(strings.TrimPrefix(header, "data:"), ";")
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return nil, invalidVoucherError()
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxVoucherBytes {
		return nil, invalidVoucherError()
	}
	return &voucherPayload{mime: mime, name: sanitizeVoucherName(name), data: data}, nil
}

// sanitizeVoucherName keeps the display name short and free of path separators
// and control characters before it is echoed back in a response header.
func sanitizeVoucherName(name string) string {
	name = strings.TrimSpace(name)
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = name[index+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '"' {
			continue
		}
		b.WriteRune(r)
	}
	runes := []rune(b.String())
	if len(runes) > 120 {
		runes = runes[:120]
	}
	return string(runes)
}

func (s *Service) RechargeUser(actor *model.User, userID int64, input RechargeInput, meta common.RequestMeta) (int64, error) {
	return s.recharge(actor, model.WalletOwnerUser, userID, input, meta)
}

func (s *Service) RechargeOrg(actor *model.User, orgID int64, input RechargeInput, meta common.RequestMeta) (int64, error) {
	return s.recharge(actor, model.WalletOwnerOrg, orgID, input, meta)
}

// recharge credits a user or organization wallet. Operations staff may attach
// a payment voucher; the amount and a note are always recorded.
func (s *Service) recharge(actor *model.User, ownerType string, ownerID int64, input RechargeInput, meta common.RequestMeta) (int64, error) {
	if actor == nil || !actor.IsStaff() {
		return 0, common.ErrForbidden
	}
	if input.AmountMicros <= 0 || input.AmountMicros > common.MaxWalletAmountMicros {
		return 0, common.NewFieldError(400, "invalid_amount", "Amount must be greater than zero", map[string]string{"amount": "Enter a positive amount"})
	}
	note := truncateNote(input.Note)
	if note == "" {
		return 0, common.NewFieldError(400, "note_required", "Add a note describing the recharge", map[string]string{"note": "A note is required"})
	}
	voucher, err := parseVoucher(input.Voucher, input.VoucherName)
	if err != nil {
		return 0, err
	}
	var balance int64
	err = s.db.Transaction(func(tx *gorm.DB) error {
		switch ownerType {
		case model.WalletOwnerUser:
			var user model.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, ownerID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return common.ErrNotFound
				}
				return err
			}
			next := user.BalanceMicros + input.AmountMicros
			if next > common.MaxWalletAmountMicros {
				return common.NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
			}
			if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Update("balance_micros", next).Error; err != nil {
				return err
			}
			balance = next
		case model.WalletOwnerOrg:
			var org model.Organization
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, ownerID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return common.ErrNotFound
				}
				return err
			}
			next := org.BalanceMicros + input.AmountMicros
			if next > common.MaxWalletAmountMicros {
				return common.NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
			}
			if err := tx.Model(&model.Organization{}).Where("id = ?", org.ID).
				Update("balance_micros", next).Error; err != nil {
				return err
			}
			balance = next
		default:
			return common.ErrNotFound
		}
		record := &model.WalletTransaction{
			OwnerType: ownerType, OwnerID: ownerID,
			AmountMicros: input.AmountMicros, BalanceAfterMicros: balance,
			Kind: model.WalletKindAdminTopup, Note: note, CreatedBy: actor.ID,
		}
		if voucher != nil {
			record.VoucherMIME = voucher.mime
			record.VoucherName = voucher.name
			record.VoucherData = voucher.data
		}
		return tx.Create(record).Error
	})
	if err != nil {
		return 0, err
	}
	action := "recharge.user"
	var auditOrgID *int64
	if ownerType == model.WalletOwnerOrg {
		action = "recharge.org"
		auditOrgID = &ownerID
	}
	s.audit.Record(actor, auditOrgID, action, map[string]any{
		"amount_micros": input.AmountMicros, "balance_micros": balance,
		"has_voucher": voucher != nil,
	}, meta)
	return balance, nil
}

// ListWalletRecords returns the recharge and adjustment history for one wallet.
func (s *Service) ListWalletRecords(actor *model.User, ownerType string, ownerID int64) ([]WalletRecordView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if ownerType != model.WalletOwnerUser && ownerType != model.WalletOwnerOrg {
		return nil, common.ErrNotFound
	}
	type row struct {
		ID                 int64
		OwnerType          string
		OwnerID            int64
		AmountMicros       int64
		BalanceAfterMicros int64
		Kind               string
		Note               string
		VoucherName        string
		HasVoucher         bool
		CreatedBy          int64
		CreatedAt          time.Time
	}
	var rows []row
	if err := s.db.Model(&model.WalletTransaction{}).
		Select(`id, owner_type, owner_id, amount_micros, balance_after_micros, kind, note,
			voucher_name, (voucher_data IS NOT NULL AND length(voucher_data) > 0) AS has_voucher,
			created_by, created_at`).
		Where("owner_type = ? AND owner_id = ? AND kind IN ?", ownerType, ownerID,
			[]string{model.WalletKindTopup, model.WalletKindAdminTopup}).
		Order("id DESC").Limit(100).Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]WalletRecordView, 0, len(rows))
	for _, item := range rows {
		views = append(views, WalletRecordView{
			ID: item.ID, OwnerType: item.OwnerType, OwnerID: item.OwnerID,
			AmountMicros: item.AmountMicros, BalanceAfterMicros: item.BalanceAfterMicros,
			Kind: item.Kind, Note: item.Note, VoucherName: item.VoucherName,
			HasVoucher: item.HasVoucher, CreatedBy: item.CreatedBy, CreatedAt: item.CreatedAt,
		})
	}
	attachChannels(s.db, views)
	return views, nil
}

// WalletRecordFilter narrows the staff-wide wallet history. Empty OwnerType and
// Kind mean every wallet and every transaction kind.
type WalletRecordFilter struct {
	OwnerType string
	Kind      string
	Search    string
	Page      int
	PageSize  int
}

// AdminWalletRecordView is one wallet transaction with the wallet owner and the
// staff member who recorded it resolved to display names.
type AdminWalletRecordView struct {
	WalletRecordView
	OwnerName     string `json:"owner_name"`
	OwnerUsername string `json:"owner_username,omitempty"`
	CreatedByName string `json:"created_by_name,omitempty"`
}

// ListAllWalletRecords returns the staff-facing recharge history across every
// user and organization wallet, newest first.
func (s *Service) ListAllWalletRecords(actor *model.User, filter WalletRecordFilter) ([]AdminWalletRecordView, int64, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	if filter.OwnerType != "" && filter.OwnerType != model.WalletOwnerUser && filter.OwnerType != model.WalletOwnerOrg {
		return nil, 0, common.NewFieldError(400, "invalid_owner_type", "Choose a user or organization", map[string]string{"owner_type": "Choose a user or organization"})
	}
	switch filter.Kind {
	// Recharge records only carry the two top-up kinds; adjustments and quota
	// moves live in the ledger but not in the recharge history.
	case "", model.WalletKindTopup, model.WalletKindAdminTopup:
	default:
		return nil, 0, common.NewFieldError(400, "invalid_kind", "Choose a supported record type", map[string]string{"kind": "Choose a supported record type"})
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}

	query := s.db.Model(&model.WalletTransaction{})
	if filter.OwnerType != "" {
		query = query.Where("owner_type = ?", filter.OwnerType)
	}
	if filter.Kind != "" {
		query = query.Where("kind = ?", filter.Kind)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		var userIDs []int64
		if err := s.db.Model(&model.User{}).
			Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ?", pattern, pattern).
			Pluck("id", &userIDs).Error; err != nil {
			return nil, 0, err
		}
		var orgIDs []int64
		if err := s.db.Model(&model.Organization{}).
			Where("LOWER(name) LIKE ?", pattern).
			Pluck("id", &orgIDs).Error; err != nil {
			return nil, 0, err
		}
		match := s.db.Where("LOWER(note) LIKE ?", pattern)
		if len(userIDs) > 0 {
			match = match.Or("owner_type = ? AND owner_id IN ?", model.WalletOwnerUser, userIDs)
		}
		if len(orgIDs) > 0 {
			match = match.Or("owner_type = ? AND owner_id IN ?", model.WalletOwnerOrg, orgIDs)
		}
		query = query.Where(match)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	type row struct {
		ID                 int64
		OwnerType          string
		OwnerID            int64
		AmountMicros       int64
		BalanceAfterMicros int64
		Kind               string
		Note               string
		VoucherName        string
		HasVoucher         bool
		CreatedBy          int64
		CreatedAt          time.Time
	}
	var rows []row
	if err := query.
		Select(`id, owner_type, owner_id, amount_micros, balance_after_micros, kind, note,
			voucher_name, (voucher_data IS NOT NULL AND length(voucher_data) > 0) AS has_voucher,
			created_by, created_at`).
		Order("id DESC").
		Offset((filter.Page - 1) * filter.PageSize).
		Limit(filter.PageSize).
		Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	userIDs := make([]int64, 0, len(rows))
	orgIDs := make([]int64, 0, len(rows))
	creatorIDs := make([]int64, 0, len(rows))
	push := func(ids *[]int64, id int64) {
		if id > 0 {
			*ids = append(*ids, id)
		}
	}
	for _, item := range rows {
		switch item.OwnerType {
		case model.WalletOwnerUser:
			push(&userIDs, item.OwnerID)
		case model.WalletOwnerOrg:
			push(&orgIDs, item.OwnerID)
		}
		push(&creatorIDs, item.CreatedBy)
	}

	type ownerInfo struct {
		ID          int64
		Name        string
		Username    string
		DisplayName string
	}
	users := map[int64]ownerInfo{}
	if len(userIDs) > 0 || len(creatorIDs) > 0 {
		ids := append(append([]int64{}, userIDs...), creatorIDs...)
		var found []ownerInfo
		if err := s.db.Model(&model.User{}).
			Select("id, username, display_name").
			Where("id IN ?", ids).
			Scan(&found).Error; err != nil {
			return nil, 0, err
		}
		for _, user := range found {
			users[user.ID] = user
		}
	}
	organizations := map[int64]string{}
	if len(orgIDs) > 0 {
		var found []ownerInfo
		if err := s.db.Model(&model.Organization{}).
			Select("id, name").
			Where("id IN ?", orgIDs).
			Scan(&found).Error; err != nil {
			return nil, 0, err
		}
		for _, org := range found {
			organizations[org.ID] = org.Name
		}
	}

	records := make([]WalletRecordView, 0, len(rows))
	for _, item := range rows {
		records = append(records, WalletRecordView{
			ID: item.ID, OwnerType: item.OwnerType, OwnerID: item.OwnerID,
			AmountMicros: item.AmountMicros, BalanceAfterMicros: item.BalanceAfterMicros,
			Kind: item.Kind, Note: item.Note, VoucherName: item.VoucherName,
			HasVoucher: item.HasVoucher, CreatedBy: item.CreatedBy, CreatedAt: item.CreatedAt,
		})
	}
	attachChannels(s.db, records)

	views := make([]AdminWalletRecordView, 0, len(rows))
	for i, item := range rows {
		view := AdminWalletRecordView{WalletRecordView: records[i]}
		switch item.OwnerType {
		case model.WalletOwnerUser:
			if user, ok := users[item.OwnerID]; ok {
				view.OwnerName = user.DisplayName
				if view.OwnerName == "" {
					view.OwnerName = user.Username
				}
				view.OwnerUsername = user.Username
			}
		case model.WalletOwnerOrg:
			view.OwnerName = organizations[item.OwnerID]
		}
		if creator, ok := users[item.CreatedBy]; ok {
			view.CreatedByName = creator.DisplayName
			if view.CreatedByName == "" {
				view.CreatedByName = creator.Username
			}
		}
		views = append(views, view)
	}
	return views, total, nil
}

// RechargeVoucher returns the stored payment proof bytes for staff review.
func (s *Service) RechargeVoucher(actor *model.User, transactionID int64) (string, string, []byte, error) {
	if actor == nil || !actor.IsStaff() {
		return "", "", nil, common.ErrForbidden
	}
	var record model.WalletTransaction
	err := s.db.Select("id", "voucher_mime", "voucher_name", "voucher_data").First(&record, transactionID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", nil, common.ErrNotFound
		}
		return "", "", nil, err
	}
	if len(record.VoucherData) == 0 {
		return "", "", nil, common.ErrNotFound
	}
	return record.VoucherMIME, record.VoucherName, record.VoucherData, nil
}
