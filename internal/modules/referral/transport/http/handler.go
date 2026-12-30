package referralhttp

import (
	"errors"
	"strings"

	"github.com/dujiao-next/internal/modules/referral/application"
	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

type handler struct{ store contract.Store }

func respond(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		response.Success(c, data)
	case errors.Is(err, contract.ErrDisabled):
		ginutil.RespondError(c, response.CodeForbidden, "error.forbidden", nil)
	case errors.Is(err, contract.ErrAccountNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
	case errors.Is(err, contract.ErrInvalidPolicy):
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
	default:
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
	}
}

func (h handler) policy(c *gin.Context) {
	p, err := h.store.Policy()
	respond(c, p, err)
}

func (h handler) setPolicy(c *gin.Context) {
	var req struct {
		Enabled       *bool `json:"enabled" binding:"required"`
		RewardPercent int64 `json:"reward_percent" binding:"min=1,max=100"`
		HoldHours     *int  `json:"hold_hours" binding:"required,min=0,max=720"`
		RedeemPercent int64 `json:"redeem_percent" binding:"min=1,max=99"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	p := domain.Policy{Enabled: *req.Enabled, RewardPercent: req.RewardPercent, HoldHours: *req.HoldHours, RedeemPercent: req.RedeemPercent}
	respond(c, p, h.store.SetPolicy(p))
}

func (h handler) dashboard(c *gin.Context) {
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	page, size := ginutil.ParsePagination(c)
	d, err := application.Summary(h.store, contract.Filter{UserID: uid, Page: page, PageSize: size})
	respond(c, d, err)
}

func page[T any](fetch func(contract.Filter) ([]T, int64, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, err := ginutil.ParseQueryUint(c.Query("user_id"), true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
			return
		}
		page, size := ginutil.ParsePagination(c)
		rows, total, err := fetch(contract.Filter{UserID: uid, Page: page, PageSize: size, ReviewOnly: c.Query("review") == "true"})
		if err != nil {
			respond(c, nil, err)
			return
		}
		response.SuccessWithPage(c, rows, response.BuildPagination(page, size, total))
	}
}

func (h handler) freeze(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	uid, err := ginutil.ParseQueryUint(c.Param("id"), true)
	if err != nil || uid == 0 || adminID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req struct {
		Frozen *bool  `json:"frozen" binding:"required"`
		Reason string `json:"reason" binding:"required,max=300"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	respond(c, gin.H{"frozen": *req.Frozen}, h.store.SetFrozen(uid, adminID, *req.Frozen, reason))
}
