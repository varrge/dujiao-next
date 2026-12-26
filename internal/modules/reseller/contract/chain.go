package contract

import (
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/shopspring/decimal"
)

// ProfileChain 是一条代理供货线：[0] 是当前代理，其后依次是它的各级上级。
type ProfileChain []resellerdomain.Profile

// Profile 返回当前代理。
func (chain ProfileChain) Profile() *resellerdomain.Profile {
	if len(chain) == 0 {
		return nil
	}
	return &chain[0]
}

// Uplines 返回当前代理的各级上级，由近到远。
func (chain ProfileChain) Uplines() ProfileChain {
	if len(chain) < 2 {
		return nil
	}
	return chain[1:]
}

// IDs 返回链上各代理的 ID，顺序与 chain 一致。
func (chain ProfileChain) IDs() []uint {
	ids := make([]uint, 0, len(chain))
	for i := range chain {
		ids = append(ids, chain[i].ID)
	}
	return ids
}

// Sellable 判断供货线是否完整且每一级都在营业；任何一级停用，其下的代理都断货。
func (chain ProfileChain) Sellable() bool {
	if len(chain) == 0 || chain[len(chain)-1].ParentID != nil {
		return false
	}
	for i := range chain {
		if chain[i].Status != resellerdomain.ProfileStatusActive {
			return false
		}
	}
	return true
}

// UnitCosts 从主站基准价逐级算出每一级的拿货单价，下标与 chain 一致。
func (chain ProfileChain) UnitCosts(mainUnit decimal.Decimal) []decimal.Decimal {
	costs := make([]decimal.Decimal, len(chain))
	supply := mainUnit.Round(2)
	for i := len(chain) - 1; i >= 0; i-- {
		supply = AddPercent(supply, chain[i].SupplyMarkupPercent.Decimal)
		costs[i] = supply
	}
	return costs
}

// UnitCost 返回当前代理的拿货单价。
func (chain ProfileChain) UnitCost(mainUnit decimal.Decimal) decimal.Decimal {
	if len(chain) == 0 {
		return mainUnit.Round(2)
	}
	return chain.UnitCosts(mainUnit)[0]
}

// AddPercent 按百分比加价并保留两位小数。
func AddPercent(amount, percent decimal.Decimal) decimal.Decimal {
	return amount.Mul(decimal.NewFromInt(100).Add(percent)).Div(decimal.NewFromInt(100)).Round(2)
}

// ApplyUplineUnlisted 把上级已下架的范围合并进当前代理的配置，使其对下级同样不可售。
func ApplyUplineUnlisted(settings, uplineUnlisted []resellerdomain.ProductSetting) []resellerdomain.ProductSetting {
	if len(uplineUnlisted) == 0 {
		return settings
	}
	merged := make([]resellerdomain.ProductSetting, len(settings))
	copy(merged, settings)
	index := make(map[SettingKey]int, len(merged))
	for i, setting := range merged {
		index[SettingKey{ProductID: setting.ProductID, SKUID: setting.SKUID}] = i
	}
	for _, hidden := range uplineUnlisted {
		key := SettingKey{ProductID: hidden.ProductID, SKUID: hidden.SKUID}
		if i, ok := index[key]; ok {
			merged[i].IsListed = false
			continue
		}
		index[key] = len(merged)
		merged = append(merged, resellerdomain.ProductSetting{
			ProductID:   hidden.ProductID,
			SKUID:       hidden.SKUID,
			PricingMode: resellerdomain.PricingModeInherit,
		})
	}
	return merged
}
