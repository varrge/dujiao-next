package gormstore

import (
	"errors"
	"strings"
	"time"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"gorm.io/gorm"
)

// withSiteConfigLock 让同一分销商的站点配置写入依次执行。
// 首次保存时配置行还不存在，没有行可锁，因此锁分销商资料行。
func (r *Store) withSiteConfigLock(resellerID uint, run func(tx *Store) error) error {
	return r.transaction(func(tx *Store) error {
		if _, err := tx.GetProfileForUpdate(resellerID); err != nil {
			return err
		}
		return run(tx)
	})
}

// UpsertSiteConfig 创建或恢复分销站点配置。
func (r *Store) UpsertSiteConfig(input resellerdomain.SiteConfig) (*resellerdomain.SiteConfig, error) {
	if input.ResellerID == 0 {
		return nil, errors.New("invalid reseller site config")
	}
	var saved *resellerdomain.SiteConfig
	err := r.withSiteConfigLock(input.ResellerID, func(tx *Store) (err error) {
		saved, err = tx.upsertSiteConfig(input)
		return err
	})
	return saved, err
}

// upsertSiteConfig 只能在 withSiteConfigLock 内调用。
func (r *Store) upsertSiteConfig(input resellerdomain.SiteConfig) (*resellerdomain.SiteConfig, error) {
	now := time.Now()
	var existing resellerdomain.SiteConfig
	err := r.db.Unscoped().Where("reseller_id = ?", input.ResellerID).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		input.CreatedAt = now
		input.UpdatedAt = now
		if err := r.db.Create(&input).Error; err != nil {
			return nil, err
		}
		return &input, nil
	}
	existing.SiteName = input.SiteName
	existing.Logo = input.Logo
	existing.Favicon = input.Favicon
	existing.AnnouncementJSON = input.AnnouncementJSON
	existing.LegalJSON = input.LegalJSON
	existing.SupportJSON = input.SupportJSON
	existing.SEOJSON = input.SEOJSON
	existing.FooterLinksJSON = input.FooterLinksJSON
	existing.NavConfigJSON = input.NavConfigJSON
	query := r.db.Unscoped()
	if existing.DeletedAt != nil {
		// 恢复被重置过的配置时不带回旧风格
		existing.ThemeJSON = input.ThemeJSON
	} else {
		// 页面风格由 UpdateSiteTheme 单独维护，保存站点配置不能覆盖它
		query = query.Omit("ThemeJSON")
	}
	existing.DeletedAt = nil
	existing.UpdatedAt = now
	if err := query.Save(&existing).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

// UpdateSiteTheme 只更新页面风格字段；尚无站点配置时创建一条空配置来承载。
func (r *Store) UpdateSiteTheme(resellerID uint, change func(current jsonmap.JSON) (jsonmap.JSON, error)) error {
	if resellerID == 0 {
		return errors.New("invalid reseller site theme")
	}
	return r.withSiteConfigLock(resellerID, func(tx *Store) error {
		config, err := tx.GetSiteConfigByResellerID(resellerID)
		if err != nil {
			return err
		}
		var current jsonmap.JSON
		if config != nil {
			current = config.ThemeJSON
		}
		theme, err := change(current)
		if err != nil {
			return err
		}
		if config == nil {
			_, err = tx.upsertSiteConfig(resellerdomain.SiteConfig{ResellerID: resellerID, ThemeJSON: theme})
			return err
		}
		return tx.db.Model(&resellerdomain.SiteConfig{}).Where("id = ?", config.ID).
			Updates(map[string]interface{}{"theme_json": theme, "updated_at": time.Now()}).Error
	})
}

// GetSiteConfigByResellerID 按分销商资料 ID 获取站点配置。
func (r *Store) GetSiteConfigByResellerID(resellerID uint) (*resellerdomain.SiteConfig, error) {
	if resellerID == 0 {
		return nil, nil
	}
	var row resellerdomain.SiteConfig
	err := r.db.Preload("Profile", "deleted_at IS NULL").Preload("Profile.User", "deleted_at IS NULL").
		Where("reseller_id = ? AND reseller_site_configs.deleted_at IS NULL", resellerID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// DeleteSiteConfigByResellerID 软删除分销商站点配置。
func (r *Store) DeleteSiteConfigByResellerID(resellerID uint) error {
	if resellerID == 0 {
		return nil
	}
	now := time.Now()
	return r.db.Model(&resellerdomain.SiteConfig{}).
		Where("reseller_id = ? AND deleted_at IS NULL", resellerID).
		Updates(map[string]interface{}{"deleted_at": &now, "updated_at": now}).Error
}

// ListSiteConfigs 查询分销商站点配置列表。
func (r *Store) ListSiteConfigs(filter resellercontract.SiteConfigListFilter) ([]resellerdomain.SiteConfigListItem, int64, error) {
	var rows []resellerdomain.SiteConfigListItem
	// 未保存或重置过配置的分销商也能直接编辑；保留已停用分销商的历史配置。
	query := r.db.Model(&resellerdomain.SiteConfigListItem{}).Table("reseller_profiles AS p").
		Joins("LEFT JOIN reseller_site_configs AS c ON c.reseller_id = p.id AND c.deleted_at IS NULL").
		Preload("Domains", func(db *gorm.DB) *gorm.DB {
			return db.Select("reseller_id", "domain", "is_primary", "status", "verification_status").
				Where("deleted_at IS NULL").Order("is_primary DESC, id ASC")
		}).
		Where("p.deleted_at IS NULL AND (p.status = ? OR c.id IS NOT NULL)", resellerdomain.ProfileStatusActive)
	if filter.ResellerID > 0 {
		query = query.Where("p.id = ?", filter.ResellerID)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		match := `LOWER(c.site_name) LIKE ? OR CAST(p.id AS TEXT) = ?
			OR EXISTS (SELECT 1 FROM reseller_domains d WHERE d.reseller_id = p.id AND d.deleted_at IS NULL AND LOWER(d.domain) LIKE ?)`
		args := []any{like, keyword, like}
		if !filter.SiteOnly {
			query = query.Joins("LEFT JOIN users AS u ON u.id = p.user_id AND u.deleted_at IS NULL")
			match += " OR LOWER(u.email) LIKE ? OR LOWER(u.display_name) LIKE ?"
			args = append(args, like, like)
		}
		query = query.Where(match, args...)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("COALESCE(c.created_at, p.created_at) >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("COALESCE(c.created_at, p.created_at) <= ?", *filter.CreatedTo)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	fields := "p.id AS reseller_id, c.id, c.site_name"
	if !filter.SiteOnly {
		query = query.Preload("Profile", "deleted_at IS NULL").Preload("Profile.User", "deleted_at IS NULL")
		fields += ", c.logo, c.favicon, c.announcement_json, c.legal_json, c.support_json, c.seo_json, c.footer_links_json, c.nav_config_json, c.theme_json, c.created_at, c.updated_at"
	}
	if err := applyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize).
		Select(fields).
		Order("p.id DESC").
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
