package application

import (
	"context"
	"regexp"
	"strings"
	"time"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type ManagementService struct {
	store resellercontract.ManagementStore
	cfg   config.ResellerConfig
}

type ResellerApplyInput struct {
	Reason string
}

type ResellerApproveInput struct {
	SupplyMarkupPercent  decimal.Decimal
	DefaultMarkupPercent decimal.Decimal
	MaxMarkupPercent     decimal.Decimal
}

type ResellerProfileUpdateInput struct {
	// SupplyMarkupPercent 为 nil 时保持原值。
	SupplyMarkupPercent  *decimal.Decimal
	DefaultMarkupPercent decimal.Decimal
	MaxMarkupPercent     decimal.Decimal
	SettlementStatus     string
	Reason               string
}

type ResellerSystemDomainInput struct {
	Subdomain string
}

type ResellerApproveResult struct {
	Profile      *resellerdomain.Profile
	SystemDomain *resellerdomain.Domain
}

// profileReviewer 是有权处理某个代理资料的人：总后台管理员，或该代理的直接上级。
type profileReviewer struct {
	adminID  uint
	uplineID uint
}

func (r profileReviewer) valid() bool {
	return r.adminID != 0 || r.uplineID != 0
}

// load 读取目标资料；上级只能取到自己的直属下级，其余一律按不存在处理，不透露是否真的存在。
func (r profileReviewer) load(store resellercontract.ManagementStore, profileID uint) (*resellerdomain.Profile, error) {
	profile, err := store.GetProfileByID(profileID)
	if err != nil {
		return nil, err
	}
	if profile == nil || (r.adminID == 0 && (profile.ParentID == nil || *profile.ParentID != r.uplineID)) {
		return nil, productcontract.ErrNotFound
	}
	return profile, nil
}

// canReopen 判断能否重新启用资料；总后台做出的停用或拒绝，上级无权推翻。
func (r profileReviewer) canReopen(profile *resellerdomain.Profile) bool {
	return r.adminID != 0 || profile.ReviewedBy == nil
}

// reviewedBy 只记录管理员；上级处理时留空。
func (r profileReviewer) reviewedBy() *uint {
	if r.adminID == 0 {
		return nil
	}
	return &r.adminID
}

func NewManagementService(store resellercontract.ManagementStore, cfg config.ResellerConfig) *ManagementService {
	return &ManagementService{store: store, cfg: cfg}
}

func (s *ManagementService) GetUserManagementSnapshot(userID uint) (*resellerdomain.Profile, []resellerdomain.Domain, bool, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, []resellerdomain.Domain{}, false, nil
	}
	profile, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, nil, false, err
	}
	if profile == nil {
		return nil, []resellerdomain.Domain{}, s.cfg.Enabled && s.cfg.SelfApplyEnabled, nil
	}
	domains, err := s.store.ListDomainsByResellerID(profile.ID)
	if err != nil {
		return nil, nil, false, err
	}
	canApply := profile.Status == resellerdomain.ProfileStatusRejected && s.cfg.Enabled && s.cfg.SelfApplyEnabled
	return profile, domains, canApply, nil
}

// Matches the precision of the decimal(10,2) profile column.
var defaultMarkupFormat = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,2})?$`)

func parseMarkupPercent(value string) (decimal.Decimal, error) {
	value = strings.TrimSpace(value)
	if !defaultMarkupFormat.MatchString(value) {
		return decimal.Zero, resellercontract.ErrDefaultMarkupInvalid
	}
	percent, err := decimal.NewFromString(value)
	if err != nil {
		return decimal.Zero, resellercontract.ErrDefaultMarkupInvalid
	}
	return percent, nil
}

func (s *ManagementService) UpdateUserDefaultMarkup(userID uint, value string) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || !s.cfg.Enabled || userID == 0 {
		return nil, resellercontract.ErrNotOpened
	}
	percent, err := parseMarkupPercent(value)
	if err != nil {
		return nil, err
	}

	var profile *resellerdomain.Profile
	err = s.store.WithinManagementTransaction(func(store resellercontract.ManagementStore) error {
		updated, err := store.UpdateActiveProfileDefaultMarkup(userID, money.FromDecimal(percent))
		if err != nil {
			return err
		}
		profile, err = store.GetProfileByUserID(userID)
		if err != nil {
			return err
		}
		if profile == nil {
			return resellercontract.ErrNotOpened
		}
		if profile.Status != resellerdomain.ProfileStatusActive {
			return resellercontract.ErrProfileInactive
		}
		if !updated {
			return resellercontract.ErrMarkupExceeded
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return profile, nil
}

func (s *ManagementService) ApplyUserReseller(userID uint, input ResellerApplyInput) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, productcontract.ErrNotFound
	}
	if !s.cfg.Enabled || !s.cfg.SelfApplyEnabled {
		return nil, resellercontract.ErrApplyDisabled
	}
	reason := strings.TrimSpace(input.Reason)
	existing, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		parentID, err := s.resolveParentID(userID)
		if err != nil {
			return nil, err
		}
		profile := &resellerdomain.Profile{
			UserID:           userID,
			ParentID:         parentID,
			Status:           resellerdomain.ProfileStatusPendingReview,
			ApplyReason:      reason,
			SettlementStatus: resellerdomain.SettlementStatusNormal,
		}
		if err := s.store.CreateProfile(profile); err != nil {
			return nil, err
		}
		return s.store.GetProfileByID(profile.ID)
	}
	switch existing.Status {
	case resellerdomain.ProfileStatusRejected:
		existing.Status = resellerdomain.ProfileStatusPendingReview
		existing.ApplyReason = reason
		existing.RejectReason = ""
		existing.ReviewedBy = nil
		existing.ReviewedAt = nil
		if err := s.store.UpdateProfile(existing); err != nil {
			return nil, err
		}
		return s.store.GetProfileByID(existing.ID)
	case resellerdomain.ProfileStatusPendingReview, resellerdomain.ProfileStatusActive:
		return existing, nil
	case resellerdomain.ProfileStatusDisabled:
		return nil, resellercontract.ErrProfileInactive
	default:
		return nil, resellercontract.ErrProfileStatusInvalid
	}
}

// resolveParentID 按账号所在站点确定直接上级；主站账号没有上级。
func (s *ManagementService) resolveParentID(userID uint) (*uint, error) {
	siteResellerID, err := s.store.GetUserSiteResellerID(userID)
	if err != nil || siteResellerID == 0 {
		return nil, err
	}
	parent, err := s.store.GetProfileByID(siteResellerID)
	if err != nil {
		return nil, err
	}
	if parent == nil || parent.Status != resellerdomain.ProfileStatusActive {
		return nil, resellercontract.ErrProfileInactive
	}
	return &parent.ID, nil
}

func (s *ManagementService) ApproveProfile(ctx context.Context, adminID, profileID uint, input ResellerApproveInput) (*ResellerApproveResult, error) {
	return s.approveProfile(ctx, profileReviewer{adminID: adminID}, profileID, input)
}

func (s *ManagementService) approveProfile(ctx context.Context, reviewer profileReviewer, profileID uint, input ResellerApproveInput) (*ResellerApproveResult, error) {
	if s == nil || s.store == nil || !reviewer.valid() || profileID == 0 {
		return nil, productcontract.ErrNotFound
	}
	if err := validateResellerProfileMarkup(input.DefaultMarkupPercent, input.MaxMarkupPercent); err != nil {
		return nil, err
	}
	if input.SupplyMarkupPercent.IsNegative() {
		return nil, resellercontract.ErrDefaultMarkupInvalid
	}
	var result *ResellerApproveResult
	err := s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		profile, err := reviewer.load(repoTx, profileID)
		if err != nil {
			return err
		}
		if profile.Status != resellerdomain.ProfileStatusPendingReview &&
			(profile.Status != resellerdomain.ProfileStatusRejected || !reviewer.canReopen(profile)) {
			return resellercontract.ErrProfileStatusInvalid
		}
		now := time.Now()
		profile.Status = resellerdomain.ProfileStatusActive
		profile.RejectReason = ""
		profile.SupplyMarkupPercent = money.FromDecimal(input.SupplyMarkupPercent)
		profile.DefaultMarkupPercent = money.FromDecimal(input.DefaultMarkupPercent)
		profile.MaxMarkupPercent = money.FromDecimal(input.MaxMarkupPercent)
		profile.SettlementStatus = resellerdomain.SettlementStatusNormal
		profile.ReviewedBy = reviewer.reviewedBy()
		profile.ReviewedAt = &now
		if err := repoTx.UpdateProfile(profile); err != nil {
			return err
		}
		result = &ResellerApproveResult{Profile: profile}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result != nil && result.SystemDomain != nil {
		_ = cache.DelResellerDomain(ctx, result.SystemDomain.Domain)
	}
	return result, nil
}

func (s *ManagementService) AssignSystemSubdomain(ctx context.Context, adminID, profileID uint, input ResellerSystemDomainInput) (*resellerdomain.Domain, error) {
	return s.assignSystemSubdomain(ctx, profileReviewer{adminID: adminID}, profileID, input)
}

func (s *ManagementService) assignSystemSubdomain(ctx context.Context, reviewer profileReviewer, profileID uint, input ResellerSystemDomainInput) (*resellerdomain.Domain, error) {
	if s == nil || s.store == nil || !reviewer.valid() || profileID == 0 {
		return nil, productcontract.ErrNotFound
	}
	base := resellercontract.NormalizeHost(s.cfg.SubdomainBase)
	if base == "" {
		return nil, resellercontract.ErrSubdomainBaseMissing
	}
	nextDomain, err := normalizeAndValidateSystemSubdomain(input.Subdomain, base, s.cfg)
	if err != nil {
		return nil, err
	}
	cacheDomains := make([]string, 0, 3)
	var updatedID uint
	err = s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		profile, err := reviewer.load(repoTx, profileID)
		if err != nil {
			return err
		}
		existingHost, err := repoTx.FindDomainByHost(nextDomain)
		if err != nil {
			return err
		}
		domains, err := repoTx.ListDomainsByResellerID(profile.ID)
		if err != nil {
			return err
		}
		var systemDomain *resellerdomain.Domain
		hasPrimary := false
		for i := range domains {
			domain := domains[i]
			if domain.IsPrimary {
				hasPrimary = true
			}
			if domain.Type == resellerdomain.DomainTypeSubdomain && systemDomain == nil {
				copyDomain := domain
				systemDomain = &copyDomain
			}
		}
		if existingHost != nil && existingHost.ResellerID != profile.ID {
			return resellercontract.ErrDomainConflict
		}
		if existingHost != nil && systemDomain != nil && existingHost.ID != systemDomain.ID {
			return resellercontract.ErrDomainConflict
		}
		// 总后台停用的域名，上级不能靠重新分配来恢复。
		if reviewer.adminID == 0 && systemDomain != nil && systemDomain.Status == resellerdomain.DomainStatusDisabled {
			return resellercontract.ErrDomainStatusInvalid
		}
		now := time.Now()
		shouldBePrimary := !hasPrimary || (systemDomain != nil && systemDomain.IsPrimary)
		if systemDomain == nil {
			row, err := repoTx.UpsertDomain(resellerdomain.Domain{
				ResellerID:         profile.ID,
				Domain:             nextDomain,
				Type:               resellerdomain.DomainTypeSubdomain,
				VerificationStatus: resellerdomain.DomainVerificationVerified,
				Status:             resellerdomain.DomainStatusActive,
				IsPrimary:          shouldBePrimary,
				VerifiedAt:         &now,
			})
			if err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "already exists") ||
					strings.Contains(strings.ToLower(err.Error()), "unique") ||
					strings.Contains(strings.ToLower(err.Error()), "duplicate") {
					return resellercontract.ErrDomainConflict
				}
				return err
			}
			updatedID = row.ID
			cacheDomains = append(cacheDomains, row.Domain)
			return nil
		}
		if systemDomain.Domain != "" {
			cacheDomains = append(cacheDomains, systemDomain.Domain)
		}
		systemDomain.Domain = nextDomain
		systemDomain.Type = resellerdomain.DomainTypeSubdomain
		systemDomain.VerificationToken = ""
		systemDomain.VerificationStatus = resellerdomain.DomainVerificationVerified
		systemDomain.Status = resellerdomain.DomainStatusActive
		systemDomain.IsPrimary = shouldBePrimary
		systemDomain.VerifiedAt = &now
		if err := repoTx.UpdateDomain(systemDomain); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "already exists") ||
				strings.Contains(strings.ToLower(err.Error()), "unique") ||
				strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				return resellercontract.ErrDomainConflict
			}
			return err
		}
		updatedID = systemDomain.ID
		cacheDomains = append(cacheDomains, systemDomain.Domain)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, domain := range cacheDomains {
		if domain != "" {
			_ = cache.DelResellerDomain(ctx, domain)
		}
	}
	return s.store.GetDomainByID(updatedID)
}

func (s *ManagementService) RejectProfile(adminID, profileID uint, reason string) (*resellerdomain.Profile, error) {
	return s.updateProfileReviewStatus(profileReviewer{adminID: adminID}, profileID, resellerdomain.ProfileStatusRejected, reason)
}

func (s *ManagementService) DisableProfile(adminID, profileID uint, reason string) (*resellerdomain.Profile, error) {
	return s.updateProfileReviewStatus(profileReviewer{adminID: adminID}, profileID, resellerdomain.ProfileStatusDisabled, reason)
}

func (s *ManagementService) RestoreProfile(adminID, profileID uint) (*resellerdomain.Profile, error) {
	return s.updateProfileReviewStatus(profileReviewer{adminID: adminID}, profileID, resellerdomain.ProfileStatusActive, "")
}

// requireUpline 返回当前用户营业中的代理资料，用于管理直属下级。
func (s *ManagementService) requireUpline(userID uint) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || !s.cfg.Enabled || userID == 0 {
		return nil, resellercontract.ErrNotOpened
	}
	profile, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, resellercontract.ErrNotOpened
	}
	if profile.Status != resellerdomain.ProfileStatusActive {
		return nil, resellercontract.ErrProfileInactive
	}
	return profile, nil
}

// ListUserDownlines 分页列出当前代理的直属下级。
func (s *ManagementService) ListUserDownlines(userID uint, page, pageSize int, status, keyword string) ([]resellercontract.Downline, int64, error) {
	upline, err := s.requireUpline(userID)
	if err != nil {
		return nil, 0, err
	}
	profiles, total, err := s.store.ListProfiles(resellercontract.ProfileListFilter{
		Page:     page,
		PageSize: pageSize,
		ParentID: upline.ID,
		Status:   status,
		Keyword:  keyword,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.withDomains(profiles)
	return rows, total, err
}

func (s *ManagementService) withDomains(profiles []resellerdomain.Profile) ([]resellercontract.Downline, error) {
	domains, err := s.store.ListPrimaryDomains(resellercontract.ProfileChain(profiles).IDs())
	if err != nil {
		return nil, err
	}
	rows := make([]resellercontract.Downline, 0, len(profiles))
	for _, profile := range profiles {
		rows = append(rows, resellercontract.Downline{Profile: profile, Domain: domains[profile.ID]})
	}
	return rows, nil
}

// ApproveUserDownline 由直接上级通过申请并设定供货加价。
func (s *ManagementService) ApproveUserDownline(ctx context.Context, userID, downlineID uint, supplyMarkup string) (*resellercontract.Downline, error) {
	percent, err := parseMarkupPercent(supplyMarkup)
	if err != nil {
		return nil, err
	}
	return s.manageDownline(userID, downlineID, func(reviewer profileReviewer) error {
		_, err := s.approveProfile(ctx, reviewer, downlineID, ResellerApproveInput{SupplyMarkupPercent: percent})
		return err
	})
}

// RejectUserDownline 由直接上级拒绝申请。
func (s *ManagementService) RejectUserDownline(userID, downlineID uint, reason string) (*resellercontract.Downline, error) {
	return s.reviewDownline(userID, downlineID, resellerdomain.ProfileStatusRejected, reason)
}

// DisableUserDownline 由直接上级停用下级。
func (s *ManagementService) DisableUserDownline(userID, downlineID uint, reason string) (*resellercontract.Downline, error) {
	return s.reviewDownline(userID, downlineID, resellerdomain.ProfileStatusDisabled, reason)
}

// RestoreUserDownline 由直接上级恢复自己停用的下级。
func (s *ManagementService) RestoreUserDownline(userID, downlineID uint) (*resellercontract.Downline, error) {
	return s.reviewDownline(userID, downlineID, resellerdomain.ProfileStatusActive, "")
}

func (s *ManagementService) reviewDownline(userID, downlineID uint, status, reason string) (*resellercontract.Downline, error) {
	return s.manageDownline(userID, downlineID, func(reviewer profileReviewer) error {
		_, err := s.updateProfileReviewStatus(reviewer, downlineID, status, reason)
		return err
	})
}

// UpdateUserDownlineSupplyMarkup 调整给直属下级的供货加价，只影响之后的新订单。
func (s *ManagementService) UpdateUserDownlineSupplyMarkup(userID, downlineID uint, value string) (*resellercontract.Downline, error) {
	percent, err := parseMarkupPercent(value)
	if err != nil {
		return nil, err
	}
	return s.manageDownline(userID, downlineID, func(reviewer profileReviewer) error {
		updated, err := s.store.UpdateDownlineSupplyMarkup(reviewer.uplineID, downlineID, money.FromDecimal(percent))
		if err == nil && !updated {
			return productcontract.ErrNotFound
		}
		return err
	})
}

// AssignUserDownlineSubdomain 为直属下级分配店铺子域名。
func (s *ManagementService) AssignUserDownlineSubdomain(ctx context.Context, userID, downlineID uint, subdomain string) (*resellercontract.Downline, error) {
	return s.manageDownline(userID, downlineID, func(reviewer profileReviewer) error {
		_, err := s.assignSystemSubdomain(ctx, reviewer, downlineID, ResellerSystemDomainInput{Subdomain: subdomain})
		return err
	})
}

// manageDownline 以直接上级的身份执行一次操作，并返回下级的最新资料。
func (s *ManagementService) manageDownline(userID, downlineID uint, action func(reviewer profileReviewer) error) (*resellercontract.Downline, error) {
	upline, err := s.requireUpline(userID)
	if err != nil {
		return nil, err
	}
	reviewer := profileReviewer{uplineID: upline.ID}
	if err := action(reviewer); err != nil {
		return nil, err
	}
	profile, err := reviewer.load(s.store, downlineID)
	if err != nil {
		return nil, err
	}
	rows, err := s.withDomains([]resellerdomain.Profile{*profile})
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

func (s *ManagementService) UpdateProfileOperationalConfig(adminID, profileID uint, input ResellerProfileUpdateInput) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || adminID == 0 || profileID == 0 {
		return nil, productcontract.ErrNotFound
	}
	if err := validateResellerProfileMarkup(input.DefaultMarkupPercent, input.MaxMarkupPercent); err != nil {
		return nil, err
	}
	if input.SupplyMarkupPercent != nil && input.SupplyMarkupPercent.IsNegative() {
		return nil, resellercontract.ErrDefaultMarkupInvalid
	}
	settlementStatus := strings.TrimSpace(input.SettlementStatus)
	if settlementStatus != "" && settlementStatus != resellerdomain.SettlementStatusNormal && settlementStatus != resellerdomain.SettlementStatusFrozen {
		return nil, resellercontract.ErrProfileStatusInvalid
	}
	var updated *resellerdomain.Profile
	err := s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		profile, err := repoTx.GetProfileByID(profileID)
		if err != nil {
			return err
		}
		if profile == nil {
			return productcontract.ErrNotFound
		}
		now := time.Now()
		if input.SupplyMarkupPercent != nil {
			profile.SupplyMarkupPercent = money.FromDecimal(*input.SupplyMarkupPercent)
		}
		profile.DefaultMarkupPercent = money.FromDecimal(input.DefaultMarkupPercent)
		profile.MaxMarkupPercent = money.FromDecimal(input.MaxMarkupPercent)
		if settlementStatus != "" {
			profile.SettlementStatus = settlementStatus
		}
		profile.ReviewedBy = &adminID
		profile.ReviewedAt = &now
		if err := repoTx.UpdateProfile(profile); err != nil {
			return err
		}
		updated = profile
		return nil
	})
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, productcontract.ErrNotFound
	}
	return s.store.GetProfileByID(profileID)
}

func (s *ManagementService) SubmitUserCustomDomain(userID uint, rawDomain string) (*resellerdomain.Domain, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, productcontract.ErrNotFound
	}
	profile, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, resellercontract.ErrNotOpened
	}
	if profile.Status != resellerdomain.ProfileStatusActive {
		return nil, resellercontract.ErrProfileInactive
	}
	domain, err := normalizeAndValidateCustomDomain(rawDomain, s.cfg)
	if err != nil {
		return nil, err
	}
	// 暂不启用 DNS 自动校验，自定义域名走后台人工审核。
	row, err := s.store.UpsertDomain(resellerdomain.Domain{
		ResellerID:         profile.ID,
		Domain:             domain,
		Type:               resellerdomain.DomainTypeCustom,
		VerificationStatus: resellerdomain.DomainVerificationPending,
		Status:             resellerdomain.DomainStatusPendingReview,
		IsPrimary:          false,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return nil, resellercontract.ErrDomainConflict
		}
		return nil, err
	}
	return row, nil
}

func (s *ManagementService) ApproveDomain(ctx context.Context, adminID, domainID uint) (*resellerdomain.Domain, error) {
	return s.updateDomainStatus(ctx, adminID, domainID, resellerdomain.DomainStatusActive)
}

func (s *ManagementService) DisableDomain(ctx context.Context, adminID, domainID uint) (*resellerdomain.Domain, error) {
	return s.updateDomainStatus(ctx, adminID, domainID, resellerdomain.DomainStatusDisabled)
}

func (s *ManagementService) SetPrimaryDomain(ctx context.Context, adminID, domainID uint) (*resellerdomain.Domain, error) {
	if s == nil || s.store == nil || adminID == 0 || domainID == 0 {
		return nil, productcontract.ErrNotFound
	}
	cacheDomains := make([]string, 0, 4)
	err := s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		target, err := repoTx.GetDomainByIDForUpdate(domainID)
		if err != nil {
			return err
		}
		if target == nil {
			return productcontract.ErrNotFound
		}
		if target.Status != resellerdomain.DomainStatusActive || target.VerificationStatus != resellerdomain.DomainVerificationVerified {
			return resellercontract.ErrDomainStatusInvalid
		}
		domains, err := repoTx.ListDomainsByResellerID(target.ResellerID)
		if err != nil {
			return err
		}
		for i := range domains {
			domain := domains[i]
			nextPrimary := domain.ID == target.ID
			if domain.IsPrimary == nextPrimary {
				if domain.Domain != "" {
					cacheDomains = append(cacheDomains, domain.Domain)
				}
				continue
			}
			domain.IsPrimary = nextPrimary
			if err := repoTx.UpdateDomain(&domain); err != nil {
				return err
			}
			if domain.Domain != "" {
				cacheDomains = append(cacheDomains, domain.Domain)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, domain := range cacheDomains {
		_ = cache.DelResellerDomain(ctx, domain)
	}
	return s.store.GetDomainByID(domainID)
}

func (s *ManagementService) updateProfileReviewStatus(reviewer profileReviewer, profileID uint, targetStatus, reason string) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || !reviewer.valid() || profileID == 0 {
		return nil, productcontract.ErrNotFound
	}
	cacheDomains := make([]string, 0, 4)
	err := s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		profile, err := reviewer.load(repoTx, profileID)
		if err != nil {
			return err
		}
		switch targetStatus {
		case resellerdomain.ProfileStatusRejected:
			if profile.Status != resellerdomain.ProfileStatusPendingReview {
				return resellercontract.ErrProfileStatusInvalid
			}
		case resellerdomain.ProfileStatusDisabled:
			if profile.Status != resellerdomain.ProfileStatusPendingReview && profile.Status != resellerdomain.ProfileStatusActive && profile.Status != resellerdomain.ProfileStatusRejected {
				return resellercontract.ErrProfileStatusInvalid
			}
			// 上级只能停用营业中的下级，否则“先停用再恢复”就能绕过审核。
			if reviewer.adminID == 0 && profile.Status != resellerdomain.ProfileStatusActive {
				return resellercontract.ErrProfileStatusInvalid
			}
		case resellerdomain.ProfileStatusActive:
			if profile.Status != resellerdomain.ProfileStatusDisabled || !reviewer.canReopen(profile) {
				return resellercontract.ErrProfileStatusInvalid
			}
		default:
			return resellercontract.ErrProfileStatusInvalid
		}
		domains, err := repoTx.ListDomainsByResellerID(profile.ID)
		if err != nil {
			return err
		}
		for i := range domains {
			if domains[i].Domain != "" {
				cacheDomains = append(cacheDomains, domains[i].Domain)
			}
		}
		now := time.Now()
		profile.Status = targetStatus
		if targetStatus == resellerdomain.ProfileStatusRejected || targetStatus == resellerdomain.ProfileStatusDisabled {
			profile.RejectReason = strings.TrimSpace(reason)
		} else {
			profile.RejectReason = ""
		}
		profile.ReviewedBy = reviewer.reviewedBy()
		profile.ReviewedAt = &now
		return repoTx.UpdateProfile(profile)
	})
	if err != nil {
		return nil, err
	}
	for _, domain := range cacheDomains {
		_ = cache.DelResellerDomain(context.Background(), domain)
	}
	return s.store.GetProfileByID(profileID)
}

func (s *ManagementService) updateDomainStatus(ctx context.Context, adminID, domainID uint, targetStatus string) (*resellerdomain.Domain, error) {
	if s == nil || s.store == nil || adminID == 0 || domainID == 0 {
		return nil, productcontract.ErrNotFound
	}
	cacheDomains := make([]string, 0, 4)
	err := s.store.WithinManagementTransaction(func(repoTx resellercontract.ManagementStore) error {
		domain, err := repoTx.GetDomainByIDForUpdate(domainID)
		if err != nil {
			return err
		}
		if domain == nil {
			return productcontract.ErrNotFound
		}
		domains, err := repoTx.ListDomainsByResellerID(domain.ResellerID)
		if err != nil {
			return err
		}
		for i := range domains {
			if domains[i].Domain != "" {
				cacheDomains = append(cacheDomains, domains[i].Domain)
			}
		}
		switch targetStatus {
		case resellerdomain.DomainStatusActive:
			if domain.Status != resellerdomain.DomainStatusPendingReview && domain.Status != resellerdomain.DomainStatusDisabled {
				return resellercontract.ErrDomainStatusInvalid
			}
			now := time.Now()
			domain.Status = resellerdomain.DomainStatusActive
			domain.VerificationStatus = resellerdomain.DomainVerificationVerified
			domain.VerifiedAt = &now
			if !hasActiveVerifiedPrimary(domains, domain.ID) {
				domain.IsPrimary = true
			}
		case resellerdomain.DomainStatusDisabled:
			if domain.Status != resellerdomain.DomainStatusPendingReview && domain.Status != resellerdomain.DomainStatusActive {
				return resellercontract.ErrDomainStatusInvalid
			}
			domain.Status = resellerdomain.DomainStatusDisabled
			wasPrimary := domain.IsPrimary
			domain.IsPrimary = false
			if wasPrimary {
				for i := range domains {
					candidate := domains[i]
					if candidate.ID == domain.ID || candidate.Status != resellerdomain.DomainStatusActive || candidate.VerificationStatus != resellerdomain.DomainVerificationVerified {
						continue
					}
					if !candidate.IsPrimary {
						candidate.IsPrimary = true
						if err := repoTx.UpdateDomain(&candidate); err != nil {
							return err
						}
					}
					break
				}
			}
		default:
			return resellercontract.ErrDomainStatusInvalid
		}
		if err := repoTx.UpdateDomain(domain); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, domain := range cacheDomains {
		_ = cache.DelResellerDomain(ctx, domain)
	}
	return s.store.GetDomainByID(domainID)
}

func validateResellerProfileMarkup(defaultMarkup, maxMarkup decimal.Decimal) error {
	if defaultMarkup.LessThan(decimal.Zero) || maxMarkup.LessThan(decimal.Zero) {
		return resellercontract.ErrProfileStatusInvalid
	}
	if maxMarkup.GreaterThan(decimal.Zero) && defaultMarkup.GreaterThan(maxMarkup) {
		return resellercontract.ErrProfileStatusInvalid
	}
	return nil
}

func hasActiveVerifiedPrimary(domains []resellerdomain.Domain, excludeID uint) bool {
	for i := range domains {
		domain := domains[i]
		if domain.ID == excludeID {
			continue
		}
		if domain.IsPrimary && domain.Status == resellerdomain.DomainStatusActive && domain.VerificationStatus == resellerdomain.DomainVerificationVerified {
			return true
		}
	}
	return false
}

func normalizeAndValidateCustomDomain(raw string, cfg config.ResellerConfig) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", resellercontract.ErrDomainInvalid
	}
	if strings.Contains(trimmed, "://") || strings.ContainsAny(trimmed, "/?#") {
		return "", resellercontract.ErrDomainInvalid
	}
	domain := resellercontract.NormalizeHost(trimmed)
	if domain == "" {
		return "", resellercontract.ErrDomainInvalid
	}
	for _, mainHost := range cfg.MainHosts {
		if domain == resellercontract.NormalizeHost(mainHost) {
			return "", resellercontract.ErrDomainMainHostNotAllowed
		}
	}
	base := resellercontract.NormalizeHost(cfg.SubdomainBase)
	if base != "" && (domain == base || strings.HasSuffix(domain, "."+base)) {
		return "", resellercontract.ErrDomainMainHostNotAllowed
	}
	return domain, nil
}

func normalizeAndValidateSystemSubdomain(raw string, base string, cfg config.ResellerConfig) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", resellercontract.ErrDomainInvalid
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, ":") || strings.ContainsAny(trimmed, "/?#") || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", resellercontract.ErrDomainInvalid
	}
	base = resellercontract.NormalizeHost(base)
	if base == "" {
		return "", resellercontract.ErrSubdomainBaseMissing
	}
	normalized := resellercontract.NormalizeHost(trimmed)
	if normalized == "" {
		return "", resellercontract.ErrDomainInvalid
	}
	domain := normalized
	if !strings.Contains(normalized, ".") {
		if !isValidResellerSubdomainLabel(normalized) {
			return "", resellercontract.ErrDomainInvalid
		}
		domain = normalized + "." + base
	}
	if domain == base || !strings.HasSuffix(domain, "."+base) {
		return "", resellercontract.ErrDomainInvalid
	}
	label := strings.TrimSuffix(domain, "."+base)
	if strings.Contains(label, ".") || !isValidResellerSubdomainLabel(label) {
		return "", resellercontract.ErrDomainInvalid
	}
	for _, mainHost := range cfg.MainHosts {
		if domain == resellercontract.NormalizeHost(mainHost) {
			return "", resellercontract.ErrDomainMainHostNotAllowed
		}
	}
	return domain, nil
}

func isValidResellerSubdomainLabel(label string) bool {
	if label == "" || len(label) > 63 {
		return false
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return false
	}
	for _, ch := range label {
		switch {
		case ch >= 'a' && ch <= 'z':
		case ch >= '0' && ch <= '9':
		case ch == '-':
		default:
			return false
		}
	}
	return true
}
