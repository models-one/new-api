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

// agentSelfView 商户/代理看自己的全量信息。
type agentSelfView struct {
	Id                  int     `json:"id"`
	ParentAgentId       int     `json:"parent_agent_id"`
	Level               int     `json:"level"`
	Type                string  `json:"type"`
	Name                string  `json:"name"`
	Status              int     `json:"status"`
	UserQuota           int     `json:"user_quota"`
	EarningQuota        int     `json:"earning_quota"`
	HistoryEarningQuota int     `json:"history_earning_quota"`
	WithdrawnQuota      int     `json:"withdrawn_quota"`
	RebateRatePercent   float64 `json:"rebate_rate_percent"`
	AffCode             string  `json:"aff_code"`
	CreatedAt           int64   `json:"created_at"`
}

// agentChildView 上级查看直接下级（严格剥离下级的终端售价、下下级数量与分润余额，保护逐级商业隐私）。
type agentChildView struct {
	Id                int     `json:"id"`
	OwnerUserId       int     `json:"owner_user_id"`
	OwnerUsername     string  `json:"owner_username"`
	Name              string  `json:"name"`
	Type              string  `json:"type"`
	Level             int     `json:"level"`
	Status            int     `json:"status"`
	RebateRatePercent float64 `json:"rebate_rate_percent"`
	CreatedAt         int64   `json:"created_at"`
}

type createAgentRequest struct {
	UserId int    `json:"user_id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
}

type setAffiliateRebateRequest struct {
	RatePercent float64 `json:"rate_percent"`
}

type adminSetAffiliateRebateRequest struct {
	AgentId     int     `json:"agent_id"`
	RatePercent float64 `json:"rate_percent"`
}

// GetSelfAgent 返回当前登录用户拥有的商户/代理信息；非代理返回 is_agent=false。
func GetSelfAgent(c *gin.Context) {
	userId := c.GetInt("id")
	agent, err := service.GetOwnedAgent(userId)
	if err == service.ErrAgentNotFound {
		common.ApiSuccess(c, gin.H{"is_agent": false})
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userQuota := 0
	affCode := ""
	if u, uErr := model.GetUserById(userId, false); uErr == nil && u != nil {
		userQuota = u.Quota
		affCode = u.AffCode
	}
	common.ApiSuccess(c, gin.H{"is_agent": true, "agent": toAgentSelfView(agent, userQuota, affCode)})
}

// GetChildAgents 返回当前商户/代理的直接下级列表。
func GetChildAgents(c *gin.Context) {
	_, children, err := service.ListChildAgents(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	views, err := toAgentChildViews(children)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, views)
}

// CreateSubAgent 上级开通自己的直接下级（支持无限多级）。
func CreateSubAgent(c *gin.Context) {
	var req createAgentRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	agent, err := service.CreateSubAgent(service.CreateAgentInput{
		OperatorUserId: c.GetInt("id"),
		TargetUserId:   req.UserId,
		Type:           req.Type,
		Name:           req.Name,
		Ip:             c.ClientIP(),
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, toAgentSelfView(agent, 0, ""))
}

// SetChildAgentRebateRate 上级给直接推广型下级设置返佣比例（0~100%）。
func SetChildAgentRebateRate(c *gin.Context) {
	childId, err := strconv.Atoi(c.Param("id"))
	if err != nil || childId <= 0 {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	var req setAffiliateRebateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.SetChildAffiliateRebateRate(c.GetInt("id"), childId, req.RatePercent); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// CreatePlatformAgent 管理员开通平台直属一级商户/代理。
func CreatePlatformAgent(c *gin.Context) {
	var req createAgentRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	agent, err := service.CreatePlatformAgent(service.CreateAgentInput{
		OperatorUserId: c.GetInt("id"),
		TargetUserId:   req.UserId,
		Type:           req.Type,
		Name:           req.Name,
		Ip:             c.ClientIP(),
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, toAgentSelfView(agent, 0, ""))
}

// SetPlatformAgentRebateRate 管理员设置平台直属推广代理返佣比例。
func SetPlatformAgentRebateRate(c *gin.Context) {
	var req adminSetAffiliateRebateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.SetPlatformAffiliateRebateRate(c.GetInt("id"), req.AgentId, req.RatePercent); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func toAgentSelfView(agent *model.Agent, userQuota int, affCode string) agentSelfView {
	return agentSelfView{
		Id:                  agent.Id,
		ParentAgentId:       agent.ParentAgentId,
		Level:               agent.Level,
		Type:                agent.Type,
		Name:                agent.Name,
		Status:              agent.Status,
		UserQuota:           userQuota,
		EarningQuota:        agent.EarningQuota,
		HistoryEarningQuota: agent.HistoryEarningQuota,
		WithdrawnQuota:      agent.WithdrawnQuota,
		RebateRatePercent:   agent.RebateRatePercent,
		AffCode:             affCode,
		CreatedAt:           agent.CreatedAt,
	}
}

func toAgentChildViews(children []*model.Agent) ([]agentChildView, error) {
	views := make([]agentChildView, 0, len(children))
	if len(children) == 0 {
		return views, nil
	}
	ownerIds := make([]int, 0, len(children))
	for _, child := range children {
		ownerIds = append(ownerIds, child.OwnerUserId)
	}
	usernames, err := model.GetAgentOwnerUsernames(ownerIds)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		views = append(views, agentChildView{
			Id:                child.Id,
			OwnerUserId:       child.OwnerUserId,
			OwnerUsername:     usernames[child.OwnerUserId],
			Name:              child.Name,
			Type:              child.Type,
			Level:             child.Level,
			Status:            child.Status,
			RebateRatePercent: child.RebateRatePercent,
			CreatedAt:         child.CreatedAt,
		})
	}
	return views, nil
}

type agentLifecycleRequest struct {
	AgentId int    `json:"agent_id"`
	Note    string `json:"note"`
}

// FreezeAgent 管理员冻结商户/代理及其整棵子树。
func FreezeAgent(c *gin.Context) {
	var req agentLifecycleRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	affected, err := service.FreezeAgentSubtree(c.GetInt("id"), req.AgentId, req.Note)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"affected": affected})
}

// UnfreezeAgent 管理员解冻商户/代理及其整棵子树。
func UnfreezeAgent(c *gin.Context) {
	var req agentLifecycleRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	affected, err := service.UnfreezeAgentSubtree(c.GetInt("id"), req.AgentId, req.Note)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"affected": affected})
}

// PromoteAgentChildren 管理员把被冻结节点的直接下级连同其子树上提到上级名下。
func PromoteAgentChildren(c *gin.Context) {
	var req agentLifecycleRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	promoted, err := service.PromoteFrozenAgentChildren(c.GetInt("id"), req.AgentId, req.Note)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"promoted": promoted})
}

type agentAdminView struct {
	Id                  int     `json:"id"`
	OwnerUserId         int     `json:"owner_user_id"`
	OwnerUsername       string  `json:"owner_username"`
	ParentAgentId       int     `json:"parent_agent_id"`
	Name                string  `json:"name"`
	Type                string  `json:"type"`
	Level               int     `json:"level"`
	Status              int     `json:"status"`
	PrimaryDomain       string  `json:"primary_domain"`
	SubUserCount        int64   `json:"sub_user_count"`
	ChildAgentCount     int64   `json:"child_agent_count"`
	EarningQuota        int     `json:"earning_quota"`
	HistoryEarningQuota int     `json:"history_earning_quota"`
	WithdrawnQuota      int     `json:"withdrawn_quota"`
	RebateRatePercent   float64 `json:"rebate_rate_percent"`
	CreatedAt           int64   `json:"created_at"`
}

// GetAdminAgentList 超管分页查看代理与商户（支持仅看平台直属一级、按父节点逐层下钻或查看全部层级）。
func GetAdminAgentList(c *gin.Context) {
	offset, limit := pageParams(c)
	status, _ := strconv.Atoi(c.DefaultQuery("status", "0"))
	parentAgentId, _ := strconv.Atoi(c.DefaultQuery("parent_agent_id", "0"))
	scope := strings.TrimSpace(c.DefaultQuery("scope", "direct"))
	rootOnly := parentAgentId == 0 && scope != "all" && c.Query("keyword") == ""
	agents, total, err := model.ListAgentsPaged(model.AgentListFilter{
		Keyword:       c.Query("keyword"),
		Status:        status,
		Type:          c.Query("type"),
		ParentAgentId: parentAgentId,
		RootOnly:      rootOnly,
	}, offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	ownerIds := make([]int, 0, len(agents))
	agentIds := make([]int, 0, len(agents))
	for _, agent := range agents {
		ownerIds = append(ownerIds, agent.OwnerUserId)
		agentIds = append(agentIds, agent.Id)
	}
	usernames, err := model.GetAgentOwnerUsernames(ownerIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	domains, _ := model.ListPrimaryDomainsByAgentIds(agentIds)
	subCounts, _ := model.CountAgentSubUsersByAgentIds(agentIds)
	childCounts, _ := model.CountDirectChildrenByAgentIds(agentIds)

	views := make([]agentAdminView, 0, len(agents))
	for _, agent := range agents {
		views = append(views, agentAdminView{
			Id:                  agent.Id,
			OwnerUserId:         agent.OwnerUserId,
			OwnerUsername:       usernames[agent.OwnerUserId],
			ParentAgentId:       agent.ParentAgentId,
			Name:                agent.Name,
			Type:                agent.Type,
			Level:               agent.Level,
			Status:              agent.Status,
			PrimaryDomain:       domains[agent.Id],
			SubUserCount:        subCounts[agent.Id],
			ChildAgentCount:     childCounts[agent.Id],
			EarningQuota:        agent.EarningQuota,
			HistoryEarningQuota: agent.HistoryEarningQuota,
			WithdrawnQuota:      agent.WithdrawnQuota,
			RebateRatePercent:   agent.RebateRatePercent,
			CreatedAt:           agent.CreatedAt,
		})
	}
	common.ApiSuccess(c, gin.H{"items": views, "total": total})
}

// GetAdminAgentPricing 管理员查看某个商户/代理的进货价与售价。
func GetAdminAgentPricing(c *gin.Context) {
	agentId, err := strconv.Atoi(c.Query("agent_id"))
	if err != nil || agentId <= 0 {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	agent, err := model.GetAgentById(agentId)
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
	groupRatios := ratio_setting.GetGroupRatioCopy()
	rows := make([]agentPricingRow, 0, len(costs))
	seen := make(map[string]bool, len(costs))
	for group, cost := range costs {
		seen[group] = true
		row := agentPricingRow{
			Group: group, PlatformGroupRatio: service.BasePlatformGroupRatio(group),
			CostRate: cost.CostRate,
			PendingCostRate: cost.PendingRate, PendingEffectiveAt: cost.PendingEffectiveAt,
		}
		if sell, ok := sells[group]; ok {
			row.SellRate = sell.SellRate
		}
		rows = append(rows, row)
	}
	for group, sell := range sells {
		if seen[group] {
			continue
		}
		rows = append(rows, agentPricingRow{
			Group: group, PlatformGroupRatio: service.BasePlatformGroupRatio(group),
			CostRate: 0, SellRate: sell.SellRate,
		})
	}
	slices.SortFunc(rows, func(a, b agentPricingRow) int { return strings.Compare(a.Group, b.Group) })
	common.ApiSuccess(c, gin.H{
		"agent_id":     agent.Id,
		"groups":       slices.Sorted(maps.Keys(groupRatios)),
		"group_ratios": groupRatios,
		"rows":         rows,
	})
}
