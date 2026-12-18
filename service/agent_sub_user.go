package service

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var (
	ErrMerchantOnlyFeature      = errors.New("仅建站型商户可使用子用户管理功能")
	ErrAffiliateDebitNotAllowed = errors.New("推广代理仅支持向直邀用户充值划转，不支持扣回额度")
	ErrSubUserTransferDirection = errors.New("划转方向不合法，仅支持 credit 或 debit")
	ErrDomainScopeMismatch      = errors.New("当前账号不属于该站点，请通过注册时的站点域名访问")
	ErrMerchantSiteSuspended    = errors.New("该站点服务已暂停，请联系站点管理员")
)

// MerchantSubUserItem 商户侧展示的名下子用户视图（已剥离令牌/密码等敏感字段）。
type MerchantSubUserItem struct {
	Id                int     `json:"id"`
	Username          string  `json:"username"`
	DisplayName       string  `json:"display_name"`
	Email             string  `json:"email"`
	Group             string  `json:"group"`
	Status            int     `json:"status"`
	Quota             int     `json:"quota"`
	UsedQuota         int     `json:"used_quota"`
	RequestCount      int     `json:"request_count"`
	CustomRatio       float64 `json:"custom_ratio"`
	CustomGroupRatios string  `json:"custom_group_ratios"`
	IsSubAgent        bool    `json:"is_sub_agent"`
	SubAgentId        int     `json:"sub_agent_id,omitempty"`
	SubAgentType      string  `json:"sub_agent_type,omitempty"`
	SubAgentName      string  `json:"sub_agent_name,omitempty"`
	CreatedAt         int64   `json:"created_at"`
}

// ListMerchantSubUsers 分页查询当前商户名下的直接子用户（经销型）或同站直邀注册用户（推广代理），并标注其中已开通为下级商户/代理的账号。
func ListMerchantSubUsers(operatorUserId int, keyword string, offset, limit int) ([]MerchantSubUserItem, int64, error) {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return nil, 0, err
	}
	var (
		users []*model.User
		total int64
	)
	if agent.Type == model.AgentTypeReseller {
		users, total, err = model.ListAgentSubUsersPaged(agent.Id, keyword, offset, limit)
	} else {
		enclosingId, fErr := findEnclosingResellerAgentId(agent)
		if fErr != nil {
			return nil, 0, fErr
		}
		users, total, err = model.ListAgentInvitedUsersPaged(enclosingId, agent.OwnerUserId, keyword, offset, limit)
	}
	if err != nil {
		return nil, 0, err
	}
	if len(users) == 0 {
		return []MerchantSubUserItem{}, total, nil
	}

	userIds := make([]int, 0, len(users))
	for _, u := range users {
		userIds = append(userIds, u.Id)
	}
	ownedMap, err := model.GetAgentsByOwnerUserIds(userIds)
	if err != nil {
		return nil, 0, err
	}

	items := make([]MerchantSubUserItem, 0, len(users))
	for _, u := range users {
		item := MerchantSubUserItem{
			Id:                u.Id,
			Username:          u.Username,
			DisplayName:       u.DisplayName,
			Email:             u.Email,
			Group:             u.Group,
			Status:            u.Status,
			Quota:             u.Quota,
			UsedQuota:         u.UsedQuota,
			RequestCount:      u.RequestCount,
			CustomRatio:       u.CustomRatio,
			CustomGroupRatios: u.CustomGroupRatios,
			CreatedAt:         u.CreatedAt,
		}
		if subAgent, ok := ownedMap[u.Id]; ok {
			item.IsSubAgent = true
			item.SubAgentId = subAgent.Id
			item.SubAgentType = subAgent.Type
			item.SubAgentName = subAgent.Name
		}
		items = append(items, item)
	}
	return items, total, nil
}

// TransferMerchantSubUserQuota 商户与直接子用户之间双向划转余额：
// direction == "credit"：扣减商户拥有者 users.quota，充值到子用户 users.quota；
// direction == "debit" ：从子用户 users.quota 扣回额度，返还到商户拥有者 users.quota。
func TransferMerchantSubUserQuota(operatorUserId, subUserId, amount int, direction, ip, note string) (ownerAfter int, subUserAfter int, err error) {
	var creditSubUser bool
	switch direction {
	case "credit":
		creditSubUser = true
	case "debit":
		creditSubUser = false
	default:
		return 0, 0, ErrSubUserTransferDirection
	}

	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return 0, 0, err
	}
	if agent.Status != model.AgentStatusActive {
		return 0, 0, ErrAgentInactive
	}
	if agent.Type == model.AgentTypeReseller {
		return model.TransferAgentSubUserQuota(agent, subUserId, amount, creditSubUser, ip, note)
	}
	if !creditSubUser {
		return 0, 0, ErrAffiliateDebitNotAllowed
	}
	enclosingId, err := findEnclosingResellerAgentId(agent)
	if err != nil {
		return 0, 0, err
	}
	return model.CreditAffiliateInvitedUserQuota(agent, enclosingId, subUserId, amount, ip, note)
}

// UpdateMerchantSubUserCustomRatio 经销型商户为自己名下指定子用户配置全局及按分组专属倍率折扣。
// 自动校验折后零售倍率不得低于商户自身的进货折扣，防止倒挂亏本。
func UpdateMerchantSubUserCustomRatio(operatorUserId, subUserId int, customRatio float64, customGroupRatiosRaw, ip string) error {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return err
	}
	if agent.Status != model.AgentStatusActive {
		return ErrAgentInactive
	}
	if agent.Type != model.AgentTypeReseller {
		return ErrMerchantOnlyFeature
	}
	if subUserId <= 0 || subUserId == agent.OwnerUserId {
		return model.ErrSubUserTransferSelf
	}
	sub, err := model.GetUserById(subUserId, false)
	if err != nil || sub == nil || sub.ParentAgentId != agent.Id {
		return model.ErrSubUserNotBelongToAgent
	}

	normRatio, normGroupRatios, groupMap, err := model.NormalizeUserCustomPricing(customRatio, customGroupRatiosRaw)
	if err != nil {
		return err
	}

	// 校验每个已配零售价的分组：折后售价不得低于商户自身进货折扣（防亏本倒挂）
	costs, err := model.GetAgentGroupCosts(agent.Id)
	if err != nil {
		return err
	}
	sells, err := model.GetAgentGroupSells(agent.Id)
	if err != nil {
		return err
	}
	for group, sell := range sells {
		cost, hasCost := costs[group]
		if !hasCost || cost.CostRate <= 0 || sell.SellRate <= 0 {
			continue
		}
		userMult := 1.0
		if r, ok := groupMap[group]; ok && r > 0 {
			userMult = r
		} else if normRatio > 0 {
			userMult = normRatio
		}
		effectiveSell := sell.SellRate * userMult
		if effectiveSell+1e-9 < cost.CostRate {
			return fmt.Errorf("分组 %s 折后零售折扣 %.4f（零售 %.4f × %.4f）不能低于您的进货折扣 %.4f",
				group, effectiveSell, sell.SellRate, userMult, cost.CostRate)
		}
	}

	if err := model.UpdateUserCustomPricing(sub.Id, normRatio, normGroupRatios); err != nil {
		return err
	}
	_ = model.RecordAgentAudit(nil, &model.AgentAuditLog{
		AgentId:        agent.Id,
		OperatorUserId: operatorUserId,
		Action:         model.AgentAuditActionSetSell,
		TargetType:     "sub_user_ratio",
		TargetId:       strconv.Itoa(sub.Id),
		OldValue:       fmt.Sprintf("ratio=%.6f groups=%s", sub.CustomRatio, sub.CustomGroupRatios),
		NewValue:       fmt.Sprintf("ratio=%.6f groups=%s", normRatio, normGroupRatios),
		Ip:             ip,
	})
	_ = model.PublishUserAuthCache(sub.Id)
	InvalidateAgentPricingCache()
	return nil
}

// ValidateHostAgentAvailableForRegistration 校验当前访问域名对应的商户站点是否允许新用户注册。
func ValidateHostAgentAvailableForRegistration(hostAgentId int) error {
	if hostAgentId <= 0 {
		return nil
	}
	return ValidateAgentChainActive(hostAgentId)
}

// EffectivePortalAgentId 计算归属于 agentId 名下的用户在登录/注册时应绑定的白标门户商户 ID：
//   - 沿 [root, ..., agentId] 自底向上查找最近一个已拥有至少一个已验证自定义域名的商户（reseller）；
//   - 若整条链上没有任何已验证域名，返回 0（使用主站作为门户，支持无域名推广裂变模式）；
//   - 若链上任一上级被冻结或缺失，返回 ErrMerchantSiteSuspended。
func EffectivePortalAgentId(agentId int) (int, error) {
	if agentId <= 0 {
		return 0, nil
	}
	agent, err := model.GetAgentById(agentId)
	if err != nil || agent == nil {
		return 0, ErrMerchantSiteSuspended
	}
	chainIds := append(model.ParseAgentPath(agent.AgentPath), agent.Id)
	nodes, err := model.GetAgentsByIds(chainIds)
	if err != nil {
		return 0, err
	}
	for _, id := range chainIds {
		node, ok := nodes[id]
		if !ok || node.Status != model.AgentStatusActive {
			return 0, ErrMerchantSiteSuspended
		}
	}
	verifiedMap, err := model.GetAgentIdsWithVerifiedDomain(chainIds)
	if err != nil {
		return 0, err
	}
	for i := len(chainIds) - 1; i >= 0; i-- {
		id := chainIds[i]
		if node := nodes[id]; node != nil && node.Type == model.AgentTypeReseller && verifiedMap[id] {
			return id, nil
		}
	}
	return 0, nil
}

// ResolveRegistrationAttribution 同时解析新注册用户的合法邀请人与归属商户（ParentAgentId）：
//   - 白标域名注册默认归属当前域名商户（hostAgentId）；
//   - 若携带同门户下的无独立域名商户或下级推广代理邀请码（?aff=），自动将新用户归属至对应商户名下，无需强制每级代理都买域名；
//   - 跨站点/跨白标域名的邀请码自动剥离，防止跨商户套利。
func ResolveRegistrationAttribution(inviterId int, hostAgentId int) (int, int) {
	if inviterId <= 0 {
		return 0, hostAgentId
	}
	inviter, err := model.GetUserById(inviterId, false)
	if err != nil || inviter == nil || inviter.Status != common.UserStatusEnabled {
		return 0, hostAgentId
	}

	if ownedAgent, aErr := GetOwnedAgent(inviter.Id); aErr == nil && ownedAgent != nil {
		if ValidateAgentChainActive(ownedAgent.Id) != nil {
			return 0, hostAgentId
		}
		targetResellerId := ownedAgent.Id
		if ownedAgent.Type == model.AgentTypeAffiliate {
			enclosingId, fErr := findEnclosingResellerAgentId(ownedAgent)
			if fErr != nil {
				return 0, hostAgentId
			}
			targetResellerId = enclosingId
		}
		if targetResellerId == 0 {
			if hostAgentId == 0 {
				return inviter.Id, 0
			}
			return 0, hostAgentId
		}
		portalId, pErr := EffectivePortalAgentId(targetResellerId)
		if pErr == nil && portalId == hostAgentId {
			return inviter.Id, targetResellerId
		}
		return 0, hostAgentId
	}

	inviterPortal, pErr := EffectivePortalAgentId(inviter.ParentAgentId)
	if pErr != nil || inviterPortal != hostAgentId {
		return 0, hostAgentId
	}
	if inviter.ParentAgentId > 0 {
		return inviter.Id, inviter.ParentAgentId
	}
	return inviter.Id, hostAgentId
}

// ResolveInviterOnHostDomain 兼容旧调用签名，仅返回同域合法邀请人 ID。
func ResolveInviterOnHostDomain(inviterId int, hostAgentId int) int {
	cleanInviter, _ := ResolveRegistrationAttribution(inviterId, hostAgentId)
	return cleanInviter
}

// ValidateUserHostAgentScope 域名级账号登录与会话隔离校验（兼容无限多级白标商户与无域名代理混合树）：
// 1. 主站（hostAgentId == 0）：允许管理员、主站直属用户，以及整条上级链均未绑定独立白标域名的代理名下用户；一旦所属商户（或其上级）绑定并验证了白标域名，子用户必须从对应白标域名登录；
// 2. 商户白标域名（hostAgentId == M > 0）：
//    - 管理员禁止在第三方自定义 CSS 白标域名使用管理会话；
//    - M 及其整条上级链必须处于正常启用状态；
//    - 允许 M 本人的拥有者（M.OwnerUserId == userId），以及有效门户归属为 M 的用户（含 M 的直属子用户、直属下级商户拥有者、以及挂在 M 下但自身未绑域名的下级代理子用户）。
func ValidateUserHostAgentScope(userId, userRole, userParentAgentId, hostAgentId int) error {
	if hostAgentId <= 0 {
		if userRole >= common.RoleAdminUser {
			return nil
		}
		if userParentAgentId <= 0 {
			return nil
		}
		portalAgentId, err := EffectivePortalAgentId(userParentAgentId)
		if err != nil {
			return err
		}
		if portalAgentId != 0 {
			return ErrDomainScopeMismatch
		}
		return nil
	}

	if userRole >= common.RoleAdminUser {
		return ErrDomainScopeMismatch
	}
	if err := ValidateAgentChainActive(hostAgentId); err != nil {
		return err
	}
	hostAgent, err := model.GetAgentById(hostAgentId)
	if err != nil || hostAgent == nil {
		return ErrMerchantSiteSuspended
	}
	if hostAgent.OwnerUserId == userId {
		return nil
	}
	if userParentAgentId <= 0 {
		return ErrDomainScopeMismatch
	}
	portalAgentId, err := EffectivePortalAgentId(userParentAgentId)
	if err != nil {
		return err
	}
	if portalAgentId == hostAgentId {
		return nil
	}
	return ErrDomainScopeMismatch
}

// ValidateAgentChainActive 校验指定商户及其整条祖先链是否全部处于 Active 状态。
func ValidateAgentChainActive(agentId int) error {
	if agentId <= 0 {
		return nil
	}
	leaf, err := model.GetAgentById(agentId)
	if err != nil || leaf == nil || leaf.Status != model.AgentStatusActive {
		return ErrMerchantSiteSuspended
	}
	ancestorIds := model.ParseAgentPath(leaf.AgentPath)
	if len(ancestorIds) == 0 {
		return nil
	}
	ancestors, err := model.GetAgentsByIds(ancestorIds)
	if err != nil {
		return ErrMerchantSiteSuspended
	}
	for _, id := range ancestorIds {
		node, ok := ancestors[id]
		if !ok || node.Status != model.AgentStatusActive {
			return ErrMerchantSiteSuspended
		}
	}
	return nil
}

// ValidateAgentChainActiveForUser 校验用户所属商户链路是否正常（供 API Key 网关与登录态拦截被冻结商户流量）。
func ValidateAgentChainActiveForUser(userParentAgentId int) error {
	if userParentAgentId <= 0 {
		return nil
	}
	return ValidateAgentChainActive(userParentAgentId)
}
