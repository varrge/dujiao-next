package referralhttp

import (
	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/gin-gonic/gin"
)

func RegisterPublicRoutes(public gin.IRoutes, store contract.Store) {
	public.GET("/referrals/policy", handler{store}.policy)
}

func RegisterUserRoutes(user gin.IRoutes, store contract.Store) {
	user.GET("/referrals/me", handler{store}.dashboard)
}

func RegisterAdminRoutes(admin gin.IRoutes, store contract.Store) {
	h := handler{store}
	admin.GET("/referrals/policy", h.policy)
	admin.PUT("/referrals/policy", h.setPolicy)
	admin.GET("/referrals/accounts", page(h.store.Accounts))
	admin.GET("/referrals/bindings", page(h.store.Bindings))
	admin.GET("/referrals/ledger", page(h.store.Entries))
	admin.PATCH("/referrals/accounts/:id/freeze", h.freeze)
}
