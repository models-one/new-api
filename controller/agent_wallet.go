package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type agentWithdrawRequest struct {
	Quota     int    `json:"quota"`
	PayeeInfo string `json:"payee_info"`
}

type agentTransferToQuotaRequest struct {
	Amount int `json:"amount"`
}

type agentWithdrawReviewRequest struct {
	Approve    bool   `json:"approve"`
	Note       string `json:"note"`
	PaymentRef string `json:"payment_ref"`
}

func pageParams(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if size < 1 || size > 100 {
		size = 20
	}
	return (page - 1) * size, size
}

type agentLedgerItemView struct {
	Id                 int    `json:"id"`
	Direction          string `json:"direction"`
	Amount             int    `json:"amount"`
	BalanceAfter       int    `json:"balance_after"`
	Source             string `json:"source"`
	CounterpartyUserId int    `json:"counterparty_user_id,omitempty"`
	Note               string `json:"note,omitempty"`
	CreatedAt          int64  `json:"created_at"`
}

// GetAgentLedger 返回自己分润钱包的资金流水（严格脱敏：剥离内部幂等键，且对手方仅保留直接下级/直属子用户）。
func GetAgentLedger(c *gin.Context) {
	agent, err := service.GetOwnedAgent(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	offset, limit := pageParams(c)
	rows, err := model.ListAgentLedger(agent.Id, offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	// 校验存量流水中的 counterparty_user_id 是否为当前代理的直接名下用户或直接下级拥有者，防止历史数据跨级穿透。
	cpIds := make([]int, 0, len(rows))
	for _, r := range rows {
		if r.CounterpartyUserId > 0 {
			cpIds = append(cpIds, r.CounterpartyUserId)
		}
	}
	allowedCp := map[int]bool{}
	if len(cpIds) > 0 {
		var directUserIds []int
		_ = model.DB.Model(&model.User{}).
			Where("id IN ? AND (parent_agent_id = ? OR inviter_id = ?)", cpIds, agent.Id, agent.OwnerUserId).
			Pluck("id", &directUserIds).Error
		for _, uid := range directUserIds {
			allowedCp[uid] = true
		}
		var directChildOwnerIds []int
		_ = model.DB.Model(&model.Agent{}).
			Where("parent_agent_id = ? AND owner_user_id IN ?", agent.Id, cpIds).
			Pluck("owner_user_id", &directChildOwnerIds).Error
		for _, uid := range directChildOwnerIds {
			allowedCp[uid] = true
		}
	}

	views := make([]agentLedgerItemView, 0, len(rows))
	for _, r := range rows {
		cp := r.CounterpartyUserId
		if cp > 0 && !allowedCp[cp] {
			cp = 0
		}
		views = append(views, agentLedgerItemView{
			Id:                 r.Id,
			Direction:          r.Direction,
			Amount:             r.Amount,
			BalanceAfter:       r.BalanceAfter,
			Source:             r.Source,
			CounterpartyUserId: cp,
			Note:               r.Note,
			CreatedAt:          r.CreatedAt,
		})
	}
	common.ApiSuccess(c, views)
}

// GetAgentWithdraws 返回自己的提现记录。
func GetAgentWithdraws(c *gin.Context) {
	agent, err := service.GetOwnedAgent(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	offset, limit := pageParams(c)
	rows, err := model.ListAgentWithdraws(agent.Id, offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

// CreateAgentWithdraw 商户/代理发起提现。
func CreateAgentWithdraw(c *gin.Context) {
	var req agentWithdrawRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	withdraw, err := service.CreateAgentWithdraw(c.GetInt("id"), req.Quota, req.PayeeInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, withdraw)
}

// TransferAgentEarningToQuota 将分润钱包可提现额度转入自身可用余额（users.quota）。
func TransferAgentEarningToQuota(c *gin.Context) {
	var req agentTransferToQuotaRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	earningAfter, userQuotaAfter, err := service.TransferAgentEarningToQuota(c.GetInt("id"), req.Amount, c.ClientIP())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"earning_quota": earningAfter,
		"user_quota":    userQuotaAfter,
	})
}

// GetPendingAgentWithdraws 管理员查看待审核提现单。
func GetPendingAgentWithdraws(c *gin.Context) {
	offset, limit := pageParams(c)
	rows, err := model.ListPendingAgentWithdraws(offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

// ReviewAgentWithdraw 管理员审核提现单，驳回时退回冻结额度。
func ReviewAgentWithdraw(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	var req agentWithdrawReviewRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.ReviewAgentWithdraw(c.GetInt("id"), id, req.Approve, req.Note, req.PaymentRef); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
