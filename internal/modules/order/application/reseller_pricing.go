package application

import (
	"sort"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/logger"
	resellerapplication "github.com/dujiao-next/internal/modules/reseller/application"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	resellerRuleSourceSKU     = resellerapplication.RuleSourceSKU
	resellerRuleSourceProduct = resellerapplication.RuleSourceProduct
	resellerRuleSourceProfile = resellerapplication.RuleSourceProfile
	resellerRuleSourceInherit = resellerapplication.RuleSourceInherit
)

// ResellerPricingResolver resolves reseller-facing prices before order transactions.
type ResellerPricingResolver struct {
	repo resellerPricingStore
}

type resellerPricingStore interface {
	GetProfileChain(resellerID uint) (resellercontract.ProfileChain, error)
	ListUnlistedSettings(resellerIDs, productIDs []uint) ([]resellerdomain.ProductSetting, error)
	ListProductSettingsForPricing(resellerID uint, productIDs, skuIDs []uint) ([]resellerdomain.ProductSetting, error)
	IsActiveRelatedAccount(resellerID, userID uint) (bool, error)
}

func NewResellerPricingResolver(repo resellerPricingStore) *ResellerPricingResolver {
	return &ResellerPricingResolver{repo: repo}
}

func (r *ResellerPricingResolver) ApplyToOrderBuildResult(tenant resellercontract.TenantContext, buyerUserID uint, result *orderBuildResult) (*resellercontract.OrderPricingContext, error) {
	if !isResellerOrderContext(tenant) {
		return nil, nil
	}
	if r == nil || r.repo == nil || result == nil || tenant.ResellerID == nil {
		return nil, ErrResellerProductNotListed
	}
	chain, err := r.loadSellableChain(*tenant.ResellerID)
	if err != nil {
		return nil, err
	}
	profile := chain.Profile()
	productIDs, skuIDs := collectOrderPlanIDs(result.Plans)
	settings, err := r.loadSettings(chain, productIDs, skuIDs)
	if err != nil {
		return nil, err
	}
	settingsByProduct, settingsBySKU := buildSettingIndexes(settings)

	ctx := &resellercontract.OrderPricingContext{
		ResellerID:     *tenant.ResellerID,
		Domain:         resellerSnapshotDomain(tenant),
		Currency:       result.Currency,
		ResellerUserID: profile.UserID,
		BuyerUserID:    buyerUserID,
		ProfitEligible: true,
		Items:          make([]resellercontract.OrderPricingItem, 0, len(result.Plans)),
		Shares:         make([]resellercontract.OrderPricingShare, 0, len(chain)),
	}
	for i, upline := range chain.Uplines() {
		ctx.Shares = append(ctx.Shares, resellercontract.OrderPricingShare{ResellerID: upline.ID, DownlineID: chain[i].ID})
	}

	for i := range result.Plans {
		plan := &result.Plans[i]
		if plan == nil || plan.Product == nil || plan.SKU == nil {
			return nil, ErrProductSKUInvalid
		}
		productSetting := settingsByProduct[plan.Product.ID]
		skuSetting := settingsBySKU[resellercontract.SettingKey{ProductID: plan.Product.ID, SKUID: plan.SKU.ID}]
		if productSetting != nil && !productSetting.IsListed {
			return nil, ErrResellerProductNotListed
		}
		if skuSetting != nil && !skuSetting.IsListed {
			return nil, ErrResellerProductNotListed
		}

		// 拿货价是上级给的价，沿上级线逐级加价得到，不直接用主站售价。
		unitCosts := chain.UnitCosts(plan.SKU.PriceAmount.Decimal)
		baseUnit := unitCosts[0]
		resellerUnit, rule, err := resolveResellerUnitAmount(profile, productSetting, skuSetting, baseUnit)
		if err != nil {
			return nil, err
		}
		if err := validateResellerUnitAmount(profile, plan.SKU, baseUnit, resellerUnit); err != nil {
			return nil, err
		}
		quantity := decimal.NewFromInt(int64(plan.Item.Quantity))
		baseTotal := baseUnit.Mul(quantity).Round(2)
		resellerTotal := resellerUnit.Mul(quantity).Round(2)
		profit := resellerTotal.Sub(baseTotal).Round(2)

		zeroMoney := money.FromDecimal(decimal.Zero)
		plan.TotalAmount = resellerTotal
		plan.CouponDiscount = decimal.Zero
		plan.MemberDiscount = decimal.Zero
		plan.PromotionDiscount = decimal.Zero
		plan.WholesaleDiscount = decimal.Zero
		plan.Item.OriginalUnitPrice = money.FromDecimal(resellerUnit)
		plan.Item.UnitPrice = money.FromDecimal(resellerUnit)
		plan.Item.OriginalTotalPrice = money.FromDecimal(resellerTotal)
		plan.Item.TotalPrice = money.FromDecimal(resellerTotal)
		plan.Item.MemberDiscount = zeroMoney
		plan.Item.CouponDiscount = zeroMoney
		plan.Item.PromotionDiscount = zeroMoney
		plan.Item.WholesaleDiscount = zeroMoney
		plan.Item.PromotionID = nil

		ctx.BaseAmount = ctx.BaseAmount.Add(baseTotal).Round(2)
		ctx.ResellerAmount = ctx.ResellerAmount.Add(resellerTotal).Round(2)
		ctx.ProfitAmount = ctx.ProfitAmount.Add(profit).Round(2)
		ctx.Items = append(ctx.Items, resellercontract.OrderPricingItem{
			ProductID:           plan.Product.ID,
			SKUID:               plan.SKU.ID,
			Quantity:            plan.Item.Quantity,
			BaseUnitAmount:      baseUnit,
			ResellerUnitAmount:  resellerUnit,
			BaseTotalAmount:     baseTotal,
			ResellerTotalAmount: resellerTotal,
			ProfitAmount:        profit,
			PricingMode:         rule.Mode,
			RuleSource:          rule.Source,
			SettingID:           rule.SettingID,
		})
		for i := range ctx.Shares {
			ctx.Shares[i].Items = append(ctx.Shares[i].Items, resellercontract.OrderPricingShareItem{
				CostUnitAmount:   unitCosts[i+1],
				SupplyUnitAmount: unitCosts[i],
			})
		}
	}

	result.OriginalAmount = decimal.Zero
	result.TotalAmount = decimal.Zero
	for _, plan := range result.Plans {
		result.OriginalAmount = result.OriginalAmount.Add(plan.TotalAmount).Round(2)
		result.TotalAmount = result.TotalAmount.Add(plan.TotalAmount.Sub(plan.CouponDiscount)).Round(2)
	}
	result.DiscountAmount = decimal.Zero
	result.MemberDiscountAmount = decimal.Zero
	result.PromotionDiscountAmount = decimal.Zero
	result.WholesaleDiscountAmount = decimal.Zero
	result.AppliedCoupon = nil
	result.OrderPromotionID = nil
	result.MemberLevelID = nil

	if err := r.applySelfDealingRisk(ctx, chain); err != nil {
		return nil, err
	}
	if ctx.ProfitEligible {
		ctx.EffectiveProfit = ctx.ProfitAmount
	} else {
		ctx.EffectiveProfit = decimal.Zero
	}
	ctx.PricingSnapshot = ctx.BuildPricingSnapshotJSON()
	ctx.RiskSnapshot = ctx.BuildRiskSnapshotJSON()
	return ctx, nil
}

func (r *ResellerPricingResolver) LoadDisplayPricingBatch(tenant resellercontract.TenantContext, products []productdomain.Product) (*resellercontract.DisplayPricingBatch, error) {
	if !isResellerOrderContext(tenant) {
		return nil, nil
	}
	if r == nil || r.repo == nil || tenant.ResellerID == nil {
		return nil, ErrResellerProductNotListed
	}
	chain, err := r.loadSellableChain(*tenant.ResellerID)
	if err != nil {
		return nil, err
	}
	productIDs, skuIDs := collectProductIDs(products)
	settings, err := r.loadSettings(chain, productIDs, skuIDs)
	if err != nil {
		return nil, err
	}
	byProduct := make(map[uint][]resellerdomain.ProductSetting)
	for _, setting := range settings {
		byProduct[setting.ProductID] = append(byProduct[setting.ProductID], setting)
	}
	return &resellercontract.DisplayPricingBatch{
		Tenant:            tenant,
		Profile:           chain.Profile(),
		Chain:             chain,
		SettingsByProduct: byProduct,
	}, nil
}

func (r *ResellerPricingResolver) ResolveDisplayPrices(tenant resellercontract.TenantContext, product *productdomain.Product, batch *resellercontract.DisplayPricingBatch) (*resellercontract.DisplayPriceResult, error) {
	if !isResellerOrderContext(tenant) {
		return nil, nil
	}
	if product == nil || batch == nil || batch.Profile == nil {
		return nil, ErrResellerProductNotListed
	}
	productSettings, skuSettings := buildSettingIndexes(batch.SettingsByProduct[product.ID])
	productSetting := productSettings[product.ID]
	if productSetting != nil && !productSetting.IsListed {
		return &resellercontract.DisplayPriceResult{Visible: false, ProductID: product.ID}, nil
	}

	result := &resellercontract.DisplayPriceResult{
		Visible:      false,
		ProductID:    product.ID,
		SKUPrices:    map[uint]money.Amount{},
		HiddenSKUIDs: map[uint]bool{},
	}
	for _, sku := range product.SKUs {
		if !sku.IsActive {
			continue
		}
		skuSetting := skuSettings[resellercontract.SettingKey{ProductID: product.ID, SKUID: sku.ID}]
		if skuSetting != nil && !skuSetting.IsListed {
			result.HiddenSKUIDs[sku.ID] = true
			continue
		}
		unitCost := batch.Chain.UnitCost(sku.PriceAmount.Decimal)
		price, _, err := resolveResellerUnitAmount(batch.Profile, productSetting, skuSetting, unitCost)
		if err == nil {
			err = validateResellerUnitAmount(batch.Profile, &sku, unitCost, price)
		}
		if err != nil {
			// 定价配置可能在保存后因基准价/成本价/上限调整而失效；
			// 展示路径不应整单失败，仅隐藏该 SKU 并记录告警，便于运营发现需修正的脏配置。
			logger.Warnw("reseller_display_price_sku_hidden",
				"reseller_id", batch.Profile.ID,
				"product_id", product.ID,
				"sku_id", sku.ID,
				"error", err.Error(),
			)
			result.HiddenSKUIDs[sku.ID] = true
			continue
		}
		money := money.FromDecimal(price)
		result.SKUPrices[sku.ID] = money
		if !result.Visible {
			result.Visible = true
			result.DisplaySKUID = sku.ID
			result.DisplayPrice = money
		}
	}
	if len(product.SKUs) == 0 {
		price, _, err := resolveResellerUnitAmount(batch.Profile, productSetting, nil, batch.Chain.UnitCost(product.PriceAmount.Decimal))
		if err != nil {
			logger.Warnw("reseller_display_price_product_hidden",
				"reseller_id", batch.Profile.ID,
				"product_id", product.ID,
				"error", err.Error(),
			)
			return &resellercontract.DisplayPriceResult{Visible: false, ProductID: product.ID}, nil
		}
		result.Visible = true
		result.DisplayPrice = money.FromDecimal(price)
	}
	return result, nil
}

func (r *ResellerPricingResolver) loadSellableChain(resellerID uint) (resellercontract.ProfileChain, error) {
	chain, err := r.repo.GetProfileChain(resellerID)
	if err != nil {
		return nil, err
	}
	if !chain.Sellable() {
		return nil, ErrResellerProductNotListed
	}
	return chain, nil
}

// loadSettings 读取当前代理的改价配置，并叠加各级上级已下架的商品。
func (r *ResellerPricingResolver) loadSettings(chain resellercontract.ProfileChain, productIDs, skuIDs []uint) ([]resellerdomain.ProductSetting, error) {
	settings, err := r.repo.ListProductSettingsForPricing(chain[0].ID, productIDs, skuIDs)
	if err != nil {
		return nil, err
	}
	uplines := chain.Uplines()
	if len(uplines) == 0 {
		return settings, nil
	}
	unlisted, err := r.repo.ListUnlistedSettings(uplines.IDs(), productIDs)
	if err != nil {
		return nil, err
	}
	return resellercontract.ApplyUplineUnlisted(settings, unlisted), nil
}

// applySelfDealingRisk 对售卖方和各级上级分别判断是否自买，自买的一方不结算差价。
func (r *ResellerPricingResolver) applySelfDealingRisk(ctx *resellercontract.OrderPricingContext, chain resellercontract.ProfileChain) error {
	profile := chain.Profile()
	if ctx == nil || profile == nil {
		return nil
	}
	relatedMatch, err := r.isRelatedBuyer(profile, ctx.BuyerUserID)
	if err != nil {
		return err
	}
	resellercontract.ApplySelfDealingRisk(ctx, profile, relatedMatch)
	for i := range ctx.Shares {
		upline := &chain[i+1]
		matched, err := r.isRelatedBuyer(upline, ctx.BuyerUserID)
		if err != nil {
			return err
		}
		if matched {
			ctx.Shares[i].ProfitBlockReason = resellercontract.ProfitBlockRelatedAccount
		}
	}
	return nil
}

func (r *ResellerPricingResolver) isRelatedBuyer(profile *resellerdomain.Profile, buyerUserID uint) (bool, error) {
	if buyerUserID == 0 || buyerUserID == profile.UserID {
		return false, nil
	}
	return r.repo.IsActiveRelatedAccount(profile.ID, buyerUserID)
}

func buildSettingIndexes(settings []resellerdomain.ProductSetting) (map[uint]*resellerdomain.ProductSetting, map[resellercontract.SettingKey]*resellerdomain.ProductSetting) {
	return resellercontract.BuildSettingIndexes(settings)
}

func resolveResellerUnitAmount(profile *resellerdomain.Profile, productSetting *resellerdomain.ProductSetting, skuSetting *resellerdomain.ProductSetting, baseUnit decimal.Decimal) (decimal.Decimal, resellerapplication.PricingRule, error) {
	return resellerapplication.ResolveUnitAmount(profile, productSetting, skuSetting, baseUnit)
}

func validateResellerUnitAmount(profile *resellerdomain.Profile, sku *productdomain.ProductSKU, baseUnit decimal.Decimal, resellerUnit decimal.Decimal) error {
	return resellerapplication.ValidateUnitAmount(profile, sku, baseUnit, resellerUnit)
}

func collectOrderPlanIDs(plans []childOrderPlan) ([]uint, []uint) {
	productIDs := make([]uint, 0, len(plans))
	skuIDs := make([]uint, 0, len(plans))
	for _, plan := range plans {
		if plan.Product != nil {
			productIDs = append(productIDs, plan.Product.ID)
		} else if plan.Item.ProductID > 0 {
			productIDs = append(productIDs, plan.Item.ProductID)
		}
		if plan.SKU != nil {
			skuIDs = append(skuIDs, plan.SKU.ID)
		} else if plan.Item.SKUID > 0 {
			skuIDs = append(skuIDs, plan.Item.SKUID)
		}
	}
	return uniqueServiceUintSlice(productIDs), uniqueServiceUintSlice(skuIDs)
}

func collectProductIDs(products []productdomain.Product) ([]uint, []uint) {
	productIDs := make([]uint, 0, len(products))
	skuIDs := []uint{}
	for _, product := range products {
		if product.ID > 0 {
			productIDs = append(productIDs, product.ID)
		}
		for _, sku := range product.SKUs {
			if sku.ID > 0 {
				skuIDs = append(skuIDs, sku.ID)
			}
		}
	}
	return uniqueServiceUintSlice(productIDs), uniqueServiceUintSlice(skuIDs)
}

func uniqueServiceUintSlice(values []uint) []uint {
	if len(values) == 0 {
		return nil
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	result := make([]uint, 0, len(values))
	var last uint
	for i, value := range values {
		if value == 0 {
			continue
		}
		if i > 0 && value == last {
			continue
		}
		result = append(result, value)
		last = value
	}
	return result
}

func isResellerOrderContext(tenant resellercontract.TenantContext) bool {
	return tenant.IsReseller()
}

func resellerSnapshotDomain(tenant resellercontract.TenantContext) string {
	return resellercontract.SnapshotDomain(tenant)
}
