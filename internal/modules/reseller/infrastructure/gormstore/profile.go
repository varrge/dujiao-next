package gormstore

import (
	"errors"
	"strings"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/money"

	"gorm.io/gorm"
)

// CreateProfile 创建分销商资料。
func (r *Store) CreateProfile(profile *resellerdomain.Profile) error {
	if profile == nil {
		return errors.New("reseller profile is nil")
	}
	return r.db.Create(profile).Error
}

// GetProfileByID 按 ID 获取分销商资料。
func (r *Store) GetProfileByID(id uint) (*resellerdomain.Profile, error) {
	if id == 0 {
		return nil, nil
	}
	var profile resellerdomain.Profile
	if err := r.db.Preload("User", "deleted_at IS NULL").
		Where("reseller_profiles.id = ? AND reseller_profiles.deleted_at IS NULL", id).
		First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// GetProfileByUserID 按用户 ID 获取分销商资料。
func (r *Store) GetProfileByUserID(userID uint) (*resellerdomain.Profile, error) {
	if userID == 0 {
		return nil, nil
	}
	var profile resellerdomain.Profile
	if err := r.db.Preload("User", "deleted_at IS NULL").
		Where("user_id = ? AND reseller_profiles.deleted_at IS NULL", userID).
		First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// UpdateProfile 更新分销商资料。
func (r *Store) UpdateProfile(profile *resellerdomain.Profile) error {
	if profile == nil || profile.ID == 0 {
		return errors.New("invalid reseller profile")
	}
	return r.db.Model(&resellerdomain.Profile{}).
		Where("id = ? AND deleted_at IS NULL", profile.ID).
		Select("*").
		Updates(profile).Error
}

// UpdateActiveProfileDefaultMarkup 在同一次写入中校验归属、状态和当前封顶。
func (r *Store) UpdateActiveProfileDefaultMarkup(userID uint, markup money.Amount) (bool, error) {
	result := r.db.Model(&resellerdomain.Profile{}).
		Where("user_id = ? AND status = ? AND deleted_at IS NULL", userID, resellerdomain.ProfileStatusActive).
		Where("(max_markup_percent = 0 OR max_markup_percent >= ?)", markup).
		Update("default_markup_percent", markup)
	return result.RowsAffected != 0, result.Error
}

// UpdateDownlineSupplyMarkup 由直接上级调整供货加价，在同一次写入中校验归属。
func (r *Store) UpdateDownlineSupplyMarkup(parentID, profileID uint, markup money.Amount) (bool, error) {
	if parentID == 0 || profileID == 0 {
		return false, nil
	}
	result := r.db.Model(&resellerdomain.Profile{}).
		Where("id = ? AND parent_id = ? AND deleted_at IS NULL", profileID, parentID).
		Update("supply_markup_percent", markup)
	return result.RowsAffected != 0, result.Error
}

// GetUserSiteResellerID 返回账号所属站点的代理 ID，主站账号为 0。
func (r *Store) GetUserSiteResellerID(userID uint) (uint, error) {
	var user userdomain.User
	if err := r.db.Select("id", "site_reseller_id").
		Where("id = ? AND deleted_at IS NULL", userID).
		First(&user).Error; err != nil {
		return 0, err
	}
	return user.SiteResellerID, nil
}

// ListProfiles 分页列出分销商资料。
func (r *Store) ListProfiles(filter resellercontract.ProfileListFilter) ([]resellerdomain.Profile, int64, error) {
	rows := make([]resellerdomain.Profile, 0)
	query := r.db.Model(&resellerdomain.Profile{}).
		Preload("User", "deleted_at IS NULL").
		Where("reseller_profiles.deleted_at IS NULL")
	if filter.UserID > 0 {
		query = query.Where("reseller_profiles.user_id = ?", filter.UserID)
	}
	if filter.ParentID > 0 {
		query = query.Where("reseller_profiles.parent_id = ?", filter.ParentID)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("reseller_profiles.status = ?", status)
	}
	if settlement := strings.TrimSpace(filter.SettlementStatus); settlement != "" {
		query = query.Where("reseller_profiles.settlement_status = ?", settlement)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		query = query.Joins("LEFT JOIN users ON users.id = reseller_profiles.user_id").
			Where("LOWER(users.email) LIKE ? OR LOWER(users.display_name) LIKE ? OR CAST(reseller_profiles.id AS TEXT) = ?", like, like, keyword)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("reseller_profiles.created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("reseller_profiles.created_at <= ?", *filter.CreatedTo)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := applyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize).
		Order("reseller_profiles.id DESC").
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// IsActiveRelatedAccount 判断用户是否为分销商已启用的关联账号，
// 或是代理本人用同一邮箱在其他站点另开的账号（各站账号独立，用户 ID 对不上）。
func (r *Store) IsActiveRelatedAccount(resellerID uint, userID uint) (bool, error) {
	if resellerID == 0 || userID == 0 {
		return false, nil
	}
	var count int64
	if err := r.db.Model(&resellerdomain.RelatedAccount{}).
		Where("reseller_id = ? AND user_id = ? AND status = ? AND deleted_at IS NULL", resellerID, userID, resellerdomain.RelatedAccountStatusActive).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.Table("reseller_profiles").
		Joins("JOIN users owner ON owner.id = reseller_profiles.user_id AND owner.deleted_at IS NULL").
		Joins("JOIN users buyer ON buyer.id = ? AND LOWER(buyer.email) = LOWER(owner.email) AND buyer.deleted_at IS NULL", userID).
		Where("reseller_profiles.id = ? AND reseller_profiles.deleted_at IS NULL", resellerID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// GetProfileChain 返回指定代理及其各级上级，由近到远；代理不存在时返回空链。
func (r *Store) GetProfileChain(resellerID uint) (resellercontract.ProfileChain, error) {
	if resellerID == 0 {
		return nil, nil
	}
	var rows []resellerdomain.Profile
	// UNION 去重保证即使数据被手工改成环也能终止。
	if err := r.db.Raw(`
		WITH RECURSIVE chain(id, parent_id) AS (
			SELECT id, parent_id FROM reseller_profiles WHERE id = ? AND deleted_at IS NULL
			UNION
			SELECT p.id, p.parent_id FROM reseller_profiles p
			JOIN chain c ON p.id = c.parent_id
			WHERE p.deleted_at IS NULL
		)
		SELECT reseller_profiles.* FROM reseller_profiles JOIN chain ON chain.id = reseller_profiles.id
	`, resellerID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]resellerdomain.Profile, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	chain := make(resellercontract.ProfileChain, 0, len(rows))
	for next := resellerID; next != 0; {
		profile, ok := byID[next]
		if !ok {
			break
		}
		delete(byID, next)
		chain = append(chain, profile)
		next = 0
		if profile.ParentID != nil {
			next = *profile.ParentID
		}
	}
	return chain, nil
}

// ListUnlistedSettings 返回一组代理在指定商品上已下架的配置。
func (r *Store) ListUnlistedSettings(resellerIDs, productIDs []uint) ([]resellerdomain.ProductSetting, error) {
	rows := make([]resellerdomain.ProductSetting, 0)
	productIDs = uniqueUintSlice(productIDs)
	if len(resellerIDs) == 0 || len(productIDs) == 0 {
		return rows, nil
	}
	err := r.db.Where("reseller_id IN ? AND product_id IN ? AND is_listed = ? AND deleted_at IS NULL", resellerIDs, productIDs, false).
		Find(&rows).Error
	return rows, err
}
