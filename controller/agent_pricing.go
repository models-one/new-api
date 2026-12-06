package controller

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

type agentRateRequest struct {
	Group string  `json:"group"`
	Rate  float64 `json:"rate"`
}

type agentAdminRateRequest struct {
	AgentId int     `json:"agent_id"`
	Group   string  `json:"group"`
	Rate    float64 `json:"rate"`
}

type agentPricingRow struct {
	Group              string  `json:"group"`
	PlatformGroupRatio float64 `json:"platform_group_ratio"`
	CostRate           float64 `json:"cost_rate"`
	SellRate           float64 `json:"sell_rate"`
	PendingCostRate    float64 `json:"pending_cost_rate"`
	PendingEffectiveAt int64   `json:"pending_effective_at"`
}

// agentChildPricingRow 上级查看给直接下级设的进货价（不含下级的终端售价）。
type agentChildPricingRow struct {
	Group              string  `json:"group"`
	PlatformGroupRatio float64 `json:"platform_group_ratio"`
	CostRate           float64 `json:"cost_rate"`
	PendingCostRate    float64 `json:"pending_cost_rate"`
	PendingEffectiveAt int64   `json:"pending_effective_at"`
}

// GetSelfAgentPricing 返回自己的进货价与售价（含从上级链路继承得到可用进货价的分组，方便多级下级直接设售价）。
func GetSelfAgentPricing(c *gin.Context) {
	agent, err := service.GetOwnedAgent(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	costs, err := model.GetAgentGroupCosts(agent.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	sells, err := model.GetAgentGroupSells(agent.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	groupSet := make(map[string]struct{})
	for g := range costs {
		groupSet[g] = struct{}{}
	}
	for g := range sells {
		groupSet[g] = struct{}{}
	}
	for g := range ratio_setting.GetGroupRatioCopy() {
		if g == "auto" {
			continue
		}
		if _, ok := service.EffectiveCostRate(agent, g); ok {
			groupSet[g] = struct{}{}
		}
	}

	groups := slices.Sorted(maps.Keys(groupSet))
	rows := make([]agentPricingRow, 0, len(groups))
	for _, group := range groups {
		row := agentPricingRow{
			Group:              group,
			PlatformGroupRatio: service.BasePlatformGroupRatio(group),
		}
		if cost, ok := costs[group]; ok {
			row.CostRate = cost.CostRate
			row.PendingCostRate = cost.PendingRate
			row.PendingEffectiveAt = cost.PendingEffectiveAt
		} else if effective, ok := service.EffectiveCostRate(agent, group); ok {
			row.CostRate = effective
		}
		if sell, ok := sells[group]; ok {
			row.SellRate = sell.SellRate
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b agentPricingRow) int { return strings.Compare(a.Group, b.Group) })
	common.ApiSuccess(c, rows)
}

// SetSelfAgentSellRate 商户设自己对终端用户的售价。
func SetSelfAgentSellRate(c *gin.Context) {
	var req agentRateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.SetOwnSellRate(c.GetInt("id"), req.Group, req.Rate); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// GetChildAgentPricing 上级查看自己给某个直接下级设的进货价。
func GetChildAgentPricing(c *gin.Context) {
	childId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	rows, err := service.ListChildCostRates(c.GetInt("id"), childId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	views := make([]agentChildPricingRow, 0, len(rows))
	for _, row := range rows {
		views = append(views, agentChildPricingRow{
			Group: row.Group, PlatformGroupRatio: service.BasePlatformGroupRatio(row.Group),
			CostRate: row.CostRate,
			PendingCostRate: row.PendingRate, PendingEffectiveAt: row.PendingEffectiveAt,
		})
	}
	slices.SortFunc(views, func(a, b agentChildPricingRow) int { return strings.Compare(a.Group, b.Group) })
	common.ApiSuccess(c, views)
}

// SetChildAgentCostRate 上级给直接下级设进货价（抬价延迟生效）。
func SetChildAgentCostRate(c *gin.Context) {
	childId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	var req agentRateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.SetChildCostRate(c.GetInt("id"), childId, req.Group, req.Rate); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// SetPlatformAgentCostRate 管理员给平台直属一级商户设进货价。
func SetPlatformAgentCostRate(c *gin.Context) {
	var req agentAdminRateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.SetPlatformAgentCostRate(c.GetInt("id"), req.AgentId, req.Group, req.Rate); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
