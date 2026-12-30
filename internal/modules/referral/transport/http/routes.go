package referralhttp

import (
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/modules/referral/contract"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// 前台站点只取域名解析结果，忽略请求中自行指定的站点。
func storefront(sites contract.Sites, serve func(handler, *gin.Context)) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant := reseller.TenantOrMain(c.Request.Context())
		if tenant.Unavailable || (!tenant.IsMain && !tenant.IsReseller()) {
			respond(c, nil, contract.ErrDisabled)
			return
		}
		serve(handler{sites.ForSite(reseller.RequestResellerID(c.Request.Context()))}, c)
	}
}

func RegisterPublicRoutes(public gin.IRoutes, sites contract.Sites) {
	public.GET("/referrals/policy", storefront(sites, handler.policy))
}

func RegisterUserRoutes(user gin.IRoutes, sites contract.Sites) {
	user.GET("/referrals/me", storefront(sites, handler.dashboard))
}

func RegisterAdminRoutes(admin gin.IRoutes, sites contract.Sites, directory reseller.SiteDirectory) {
	scoped := func(serve func(handler, *gin.Context)) gin.HandlerFunc {
		return func(c *gin.Context) {
			raw, supplied := c.GetQuery("site_id")
			id, err := ginutil.ParseQueryUint(raw, false)
			// 修改时必须明确选择站点（主站为 0），禁止漏传或重复传参时误改主站。
			if err != nil || id > 1<<63-1 || (!supplied && c.Request.Method != http.MethodGet) ||
				(supplied && (strings.TrimSpace(raw) == "" || len(c.QueryArray("site_id")) != 1)) {
				ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
				return
			}
			if id != 0 {
				profile, err := directory.GetProfileByID(id)
				if err != nil {
					respond(c, nil, err)
					return
				}
				if profile == nil {
					ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
					return
				}
			}
			serve(handler{sites.ForSite(id)}, c)
		}
	}
	admin.GET("/referrals/sites", func(c *gin.Context) {
		page, size := ginutil.ParsePagination(c)
		rows, total, err := directory.ListSiteConfigs(reseller.SiteConfigListFilter{
			SiteOnly: true, Page: page, PageSize: size, Keyword: strings.TrimSpace(c.Query("keyword")),
		})
		if err != nil {
			respond(c, nil, err)
			return
		}
		// 财务和系统角色只需要辨别店铺，不返回店主资料或完整配置。
		options := make([]gin.H, 0, len(rows))
		for _, row := range rows {
			option := gin.H{"id": row.ResellerID, "name": row.SiteName}
			if len(row.Domains) != 0 {
				option["domain"] = row.Domains[0].Domain
			}
			options = append(options, option)
		}
		response.SuccessWithPage(c, options, response.BuildPagination(page, size, total))
	})
	admin.GET("/referrals/policy", scoped(handler.policy))
	admin.PUT("/referrals/policy", scoped(handler.setPolicy))
	admin.GET("/referrals/accounts", scoped(func(h handler, c *gin.Context) { page(h.store.Accounts)(c) }))
	admin.GET("/referrals/bindings", scoped(func(h handler, c *gin.Context) { page(h.store.Bindings)(c) }))
	admin.GET("/referrals/ledger", scoped(func(h handler, c *gin.Context) { page(h.store.Entries)(c) }))
	admin.PATCH("/referrals/accounts/:id/freeze", scoped(handler.freeze))
}
