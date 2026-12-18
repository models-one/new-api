package service

import (
	"fmt"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
)

const agentPricingTTLSeconds int64 = 30

// agentRawPricingEntry 缓存数据库解析出的代理原始折扣链路（未乘平台分组基准倍率 G）。
// 读取时实时乘上当前内存中的平台分组倍率，保证管理员修改平台分组倍率后零延迟折上折生效。
type agentRawPricingEntry struct {
	applies      bool
	leafAgentId  int
	selfUse      bool
	rawPaidRate  float64
	rawAncestors []types.AgentChainNode
	expiresAt    int64
}

var (
	agentPricingCacheMu sync.RWMutex
	agentPricingCache   = map[string]agentRawPricingEntry{}
)

// InvalidateAgentPricingCache 在改价、建树、冻结/解冻、上提接管之后整体清空定价缓存。
func InvalidateAgentPricingCache() {
	agentPricingCacheMu.Lock()
	agentPricingCache = map[string]agentRawPricingEntry{}
	agentPricingCacheMu.Unlock()
}

// BasePlatformGroupRatio 返回平台对某分组配置的基准倍率（负值防御性钳制为 0）。
func BasePlatformGroupRatio(group string) float64 {
	if group == "" {
		return 1
	}
	r := ratio_setting.GetGroupRatio(group)
	if r < 0 {
		return 0
	}
	return r
}

// ResolveAgentPricing 解析某用户在某分组下的无限多级代理折上折定价链路（平台分组基准倍率 × 代理折扣倍率）。
func ResolveAgentPricing(userId int, group string) types.AgentPricingChain {
	if userId <= 0 || group == "" {
		return types.AgentPricingChain{}
	}
	if !operation_setting.GetAgentSetting().Enabled {
		return types.AgentPricingChain{Group: group}
	}
	key := fmt.Sprintf("%d:%s", userId, group)
	now := common.GetTimestamp()

	agentPricingCacheMu.RLock()
	entry, ok := agentPricingCache[key]
	agentPricingCacheMu.RUnlock()
	if !ok || entry.expiresAt <= now {
		entry = resolveRawAgentPricingFromDB(userId, group)
		entry.expiresAt = now + agentPricingTTLSeconds
		agentPricingCacheMu.Lock()
		agentPricingCache[key] = entry
		agentPricingCacheMu.Unlock()
	}

	if !entry.applies {
		return types.AgentPricingChain{Group: group}
	}

	baseRatio := BasePlatformGroupRatio(group)
	ancestors := make([]types.AgentChainNode, len(entry.rawAncestors))
	for i, node := range entry.rawAncestors {
		ancestors[i] = types.AgentChainNode{
			AgentId:     node.AgentId,
			OwnerUserId: node.OwnerUserId,
			CostRate:    baseRatio * node.CostRate,
		}
	}
	return types.AgentPricingChain{
		Applies:        true,
		Group:          group,
		BaseGroupRatio: baseRatio,
		LeafAgentId:    entry.leafAgentId,
		SelfUse:        entry.selfUse,
		PaidRate:       baseRatio * entry.rawPaidRate,
		Ancestors:      ancestors,
	}
}

func resolveRawAgentPricingFromDB(userId int, group string) agentRawPricingEntry {
	user, err := model.GetUserById(userId, false)
	if err != nil {
		return agentRawPricingEntry{}
	}

	leaf, selfUse := resolvePricingLeaf(user)
	if leaf == nil || leaf.Status != model.AgentStatusActive {
		return agentRawPricingEntry{}
	}

	ancestors, ok := buildAgentCostChain(leaf, group)
	if !ok {
		// 严禁下级在未被上级显式配置进货价时继承上级的进货价（防商业机密泄露）。
		// 若是经销型商户拥有者自用但上级尚未给其配置该分组进货价，则按普通归属客户回退到直接上级的公开零售价（若上级也没配零售价则走平台标准价）。
		if selfUse && leaf.ParentAgentId > 0 {
			parent, pErr := model.GetAgentById(leaf.ParentAgentId)
			if pErr == nil && parent != nil && parent.Status == model.AgentStatusActive {
				if parentAncestors, pOk := buildAgentCostChain(parent, group); pOk {
					if parentSells, sErr := model.GetAgentGroupSells(parent.Id); sErr == nil {
						if sell, sOk := parentSells[group]; sOk && sell.SellRate > 0 {
							paidRate := sell.SellRate
							if uRate, uOk := user.EffectiveCustomRatio(group); uOk {
								paidRate = sell.SellRate * uRate
								minCost := parentAncestors[len(parentAncestors)-1].CostRate
								if paidRate < minCost {
									paidRate = minCost
								}
							}
							return agentRawPricingEntry{
								applies:      true,
								leafAgentId:  parent.Id,
								selfUse:      false,
								rawPaidRate:  paidRate,
								rawAncestors: parentAncestors,
							}
						}
					}
				}
			}
		}
		return agentRawPricingEntry{}
	}

	entry := agentRawPricingEntry{
		leafAgentId:  leaf.Id,
		selfUse:      selfUse,
		rawAncestors: ancestors,
	}
	if selfUse {
		entry.applies = true
		entry.rawPaidRate = ancestors[len(ancestors)-1].CostRate
		return entry
	}

	sells, err := model.GetAgentGroupSells(leaf.Id)
	if err != nil {
		return agentRawPricingEntry{}
	}
	sell, ok := sells[group]
	if !ok {
		return agentRawPricingEntry{}
	}
	entry.applies = true
	paidRate := sell.SellRate
	if uRate, uOk := user.EffectiveCustomRatio(group); uOk {
		paidRate = sell.SellRate * uRate
		minCost := ancestors[len(ancestors)-1].CostRate
		if paidRate < minCost {
			paidRate = minCost
		}
	}
	entry.rawPaidRate = paidRate
	return entry
}

// resolvePricingLeaf 判定用户按谁的价计费：
// 商户（经销型代理）拥有者自用按自身进货价，其余用户按其归属商户的终端售价。
func resolvePricingLeaf(user *model.User) (*model.Agent, bool) {
	owned, err := model.GetAgentByOwnerUserId(user.Id)
	if err == nil && owned != nil &&
		owned.Type == model.AgentTypeReseller &&
		owned.ParentAgentId == user.ParentAgentId {
		return owned, true
	}
	if user.ParentAgentId == 0 {
		return nil, false
	}
	parent, err := model.GetAgentById(user.ParentAgentId)
	if err != nil {
		return nil, false
	}
	return parent, false
}

// buildAgentCostChain 展开根→叶各级的进货倍率（支持任意深度，且校验整条祖先链全部处于正常启用状态）。
// 安全红线：每一级节点都必须由其直接上级显式配置独立的进货倍率，严禁未配置时回退继承上级进货倍率，防止上级保密进货价泄露给下级。
func buildAgentCostChain(leaf *model.Agent, group string) ([]types.AgentChainNode, bool) {
	ids := append(model.ParseAgentPath(leaf.AgentPath), leaf.Id)
	agentsMap, err := model.GetAgentsByIds(ids)
	if err != nil {
		return nil, false
	}
	for _, id := range ids {
		node, ok := agentsMap[id]
		if !ok || node.Status != model.AgentStatusActive {
			return nil, false
		}
	}

	costs, err := model.GetAgentGroupCostsByAgentIds(ids, group)
	if err != nil {
		return nil, false
	}

	nodes := make([]types.AgentChainNode, 0, len(ids))
	for _, id := range ids {
		cost, ok := costs[id]
		if !ok || cost.CostRate <= 0 {
			return nil, false
		}
		nodes = append(nodes, types.AgentChainNode{
			AgentId:     id,
			OwnerUserId: agentsMap[id].OwnerUserId,
			CostRate:    cost.CostRate,
		})
	}
	return nodes, true
}

// ApplyUserCustomRatio 若指定用户在某分组下配置了单用户专属折扣（按分组优先，其次全局），则在 baseRatio 基础上折上折相乘。
func ApplyUserCustomRatio(userId int, group string, baseRatio float64) (float64, bool) {
	if userId <= 0 || baseRatio <= 0 {
		return baseRatio, false
	}
	uRate, ok := model.GetUserCustomRatioForGroup(userId, group)
	if !ok {
		return baseRatio, false
	}
	return baseRatio * uRate, true
}

// AgentGroupRatio 返回该用户在某分组下应当生效的绝对倍率。
func AgentGroupRatio(userId int, group string) (float64, bool) {
	chain := ResolveAgentPricing(userId, group)
	if !chain.Applies {
		return 0, false
	}
	return chain.PaidRate, true
}

// AgentDomainGroupRatio 返回未登录访客在某已验证白标商户域名上浏览模型广场/定价页时应展示的折上折零售倍率（平台分组基准倍率 × 商户零售折扣倍率）。
func AgentDomainGroupRatio(agentId int, group string) (float64, bool) {
	if agentId <= 0 || group == "" || !operation_setting.GetAgentSetting().Enabled {
		return 0, false
	}
	agent, err := model.GetAgentById(agentId)
	if err != nil || agent == nil || agent.Status != model.AgentStatusActive || agent.Type != model.AgentTypeReseller {
		return 0, false
	}
	if _, ok := buildAgentCostChain(agent, group); !ok {
		return 0, false
	}
	sells, err := model.GetAgentGroupSells(agent.Id)
	if err != nil {
		return 0, false
	}
	sell, ok := sells[group]
	if !ok || sell.SellRate <= 0 {
		return 0, false
	}
	return BasePlatformGroupRatio(group) * sell.SellRate, true
}

// EnsureAgentPricing 取本次请求的链路快照，没有就解析一次并挂到 RelayInfo 上。
func EnsureAgentPricing(relayInfo *relaycommon.RelayInfo) *types.AgentPricingChain {
	if relayInfo == nil {
		return nil
	}
	if relayInfo.AgentPricing != nil && relayInfo.AgentPricing.Group == relayInfo.UsingGroup {
		return relayInfo.AgentPricing
	}
	chain := ResolveAgentPricing(relayInfo.UserId, relayInfo.UsingGroup)
	relayInfo.AgentPricing = &chain
	return relayInfo.AgentPricing
}
