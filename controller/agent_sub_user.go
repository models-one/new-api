package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type merchantSubUserTransferRequest struct {
	Amount    int    `json:"amount"`
	Direction string `json:"direction"` // "credit"（给子用户充值）| "debit"（从子用户扣回）
	Note      string `json:"note"`
}

// GetMerchantSubUsers 商户分页查询名下直接归属的子用户列表。
func GetMerchantSubUsers(c *gin.Context) {
	offset, limit := pageParams(c)
	items, total, err := service.ListMerchantSubUsers(c.GetInt("id"), c.Query("keyword"), offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"items": items,
		"total": total,
	})
}

// TransferMerchantSubUserQuota 商户向名下直接子用户充值划转或扣回额度。
func TransferMerchantSubUserQuota(c *gin.Context) {
	subUserId, err := strconv.Atoi(c.Param("id"))
	if err != nil || subUserId <= 0 {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	var req merchantSubUserTransferRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	ownerAfter, subUserAfter, err := service.TransferMerchantSubUserQuota(
		c.GetInt("id"), subUserId, req.Amount, req.Direction, c.ClientIP(), req.Note,
	)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"owner_quota":    ownerAfter,
		"sub_user_quota": subUserAfter,
	})
}
