package service

import (
	"fmt"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
)

const agentPricingTTLSeconds int64 = 30

type agentPricingCacheEntry struct {
	chain     types.AgentPricingChain
	expiresAt int64
}

var (
	agentPricingCacheMu sync.RWMutex
	agentPricingCache   = map[string]agentPricingCacheEntry{}
)

// InvalidateAgentPricingCache 在改价、建树、冻结/解冻、上提接管之后整体清空定价缓存。
func InvalidateAgentPricingCache() {
	agentPricingCacheMu.Lock()
	agentPricingCache = map[string]agentPricingCacheEntry{}
	agentPricingCacheMu.Unlock()
}

// ResolveAgentPricing 解析某用户在某分组下的无限多级代理定价链路。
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
	if ok && entry.expiresAt > now {
		return entry.chain
	}

	chain := resolveAgentPricingFromDB(userId, group)
	chain.Group = group
	agentPricingCacheMu.Lock()
	agentPricingCache[key] = agentPricingCacheEntry{chain: chain, expiresAt: now + agentPricingTTLSeconds}
	agentPricingCacheMu.Unlock()
	return chain
}

func resolveAgentPricingFromDB(userId int, group string) types.AgentPricingChain {
	user, err := model.GetUserById(userId, false)
	if err != nil {
		return types.AgentPricingChain{}
	}

	leaf, selfUse := resolvePricingLeaf(user)
	if leaf == nil || leaf.Status != model.AgentStatusActive {
		return types.AgentPricingChain{}
	}

	ancestors, ok := buildAgentCostChain(leaf, group)
	if !ok {
		return types.AgentPricingChain{}
	}

	chain := types.AgentPricingChain{
		LeafAgentId: leaf.Id,
		SelfUse:     selfUse,
		Ancestors:   ancestors,
	}
	if selfUse {
		chain.Applies = true
		chain.PaidRate = ancestors[len(ancestors)-1].CostRate
		return chain
	}

	sells, err := model.GetAgentGroupSells(leaf.Id)
	if err != nil {
		return types.AgentPricingChain{}
	}
	sell, ok := sells[group]
	if !ok {
		return types.AgentPricingChain{}
	}
	chain.Applies = true
	chain.PaidRate = sell.SellRate
	return chain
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
	for i, id := range ids {
		rate := 0.0
		if cost, ok := costs[id]; ok {
			rate = cost.CostRate
		} else if i > 0 {
			rate = nodes[i-1].CostRate
		} else {
			return nil, false
		}
		if rate <= 0 {
			return nil, false
		}
		nodes = append(nodes, types.AgentChainNode{
			AgentId:     id,
			OwnerUserId: agentsMap[id].OwnerUserId,
			CostRate:    rate,
		})
	}
	return nodes, true
}

// AgentGroupRatio 返回该用户在某分组下应当生效的绝对倍率。
func AgentGroupRatio(userId int, group string) (float64, bool) {
	chain := ResolveAgentPricing(userId, group)
	if !chain.Applies {
		return 0, false
	}
	return chain.PaidRate, true
}

// AgentDomainGroupRatio 返回未登录访客在某已验证白标商户域名上浏览模型广场/定价页时应展示的零售倍率。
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
	return sell.SellRate, true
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
