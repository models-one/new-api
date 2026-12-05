package service

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// affiliateCut 一次分润里某个推广分销节点应得的部分。
// CounterpartyUserId 严格限定为该推广节点的直接下一跳（直接邀请的客户，或直接下级推广员的拥有者），防止跨级穿透客户身份。
type affiliateCut struct {
	AgentId            int
	CounterpartyUserId int
	Amount             int
}

// splitAffiliateRebate 从某一级商户（agentId）的差价利润里切出无限多级推广返佣。
//
// 支持两种拓扑且无层数上限（以 visited 集合做防环保护，彻底移除 40 层限制）：
// 1. 树形多级推广链（推荐标准拓扑）：商户 A -> E1 -> E2 -> ... -> Ek -> 终端客户。
//    E1 按自身比例从 A 的差价里切出 pool_1，E2 按自身比例从 pool_1 里切出 pool_2，依此类推至任意深度；
// 2. 同级邀请链（兼容拓扑）：E1、E2 均直属于 A（ParentAgentId == A.Id），通过 owner.InviterId 串联，
//    消费客户由下线邀请，上线从下线所得返佣池中继续按比例切分。
//
// 两种拓扑下均严格满足对账恒等式：商户剩余净得 + 各推广节点净得 == 原始差价 margin。
func splitAffiliateRebate(agentId, margin, consumerUserId int) ([]affiliateCut, int) {
	if margin <= 0 || consumerUserId <= 0 {
		return nil, margin
	}
	consumer, err := model.GetUserById(consumerUserId, false)
	if err != nil || consumer.InviterId <= 0 {
		return nil, margin
	}

	leafNode, err := model.GetAgentByOwnerUserId(consumer.InviterId)
	if err != nil || leafNode == nil || leafNode.Type != model.AgentTypeAffiliate ||
		leafNode.Status != model.AgentStatusActive || leafNode.RebateRatePercent <= 0 {
		return nil, margin
	}

	// 路径一：树形无限级子推广链（A 是 leafNode 祖先链上的上级商户，如 /.../A/E1/E2/.../）
	pathIds := model.ParseAgentPath(leafNode.AgentPath)
	if idx := slices.Index(pathIds, agentId); idx >= 0 && leafNode.ParentAgentId != agentId {
		affIds := append(slices.Clone(pathIds[idx+1:]), leafNode.Id)
		return splitHierarchicalAffiliateChain(affIds, margin, consumerUserId)
	}

	// 路径二：直接挂在 agentId 下的单层或同级 InviterId 串联链（无层数上限，visited 防环）
	if leafNode.ParentAgentId != agentId {
		return nil, margin
	}

	cuts := make([]affiliateCut, 0, 2)
	remaining := margin
	pool := 0
	inviterUserId := consumer.InviterId
	visitedUsers := make(map[int]struct{})
	var current *model.Agent

	for inviterUserId > 0 {
		if _, seen := visitedUsers[inviterUserId]; seen {
			break
		}
		visitedUsers[inviterUserId] = struct{}{}

		node, err := model.GetAgentByOwnerUserId(inviterUserId)
		if err != nil || node == nil || node.Type != model.AgentTypeAffiliate ||
			node.Status != model.AgentStatusActive || node.RebateRatePercent <= 0 {
			break
		}
		if current == nil && node.ParentAgentId != agentId {
			break
		}
		if current != nil && node.ParentAgentId != current.ParentAgentId {
			break
		}

		source := remaining
		if current != nil {
			source = pool
		}
		amount := common.QuotaFromFloat(float64(source) * node.RebateRatePercent / 100)
		if amount <= 0 {
			break
		}
		counterparty := consumerUserId
		if current == nil {
			remaining -= amount
		} else {
			cuts[len(cuts)-1].Amount -= amount
			counterparty = current.OwnerUserId
		}
		cuts = append(cuts, affiliateCut{
			AgentId:            node.Id,
			CounterpartyUserId: counterparty,
			Amount:             amount,
		})
		pool = amount

		current = node
		owner, err := model.GetUserById(node.OwnerUserId, false)
		if err != nil || owner.InviterId <= 0 {
			break
		}
		inviterUserId = owner.InviterId
	}

	return filterPositiveCuts(cuts), remaining
}

func splitHierarchicalAffiliateChain(affIds []int, margin int, consumerUserId int) ([]affiliateCut, int) {
	if len(affIds) == 0 {
		return nil, margin
	}
	nodesMap, err := model.GetAgentsByIds(affIds)
	if err != nil {
		return nil, margin
	}

	cuts := make([]affiliateCut, 0, len(affIds))
	remaining := margin
	pool := 0

	for i, id := range affIds {
		node, ok := nodesMap[id]
		if !ok || node.Type != model.AgentTypeAffiliate ||
			node.Status != model.AgentStatusActive || node.RebateRatePercent <= 0 {
			return nil, margin
		}
		source := remaining
		if i > 0 {
			source = pool
		}
		amount := common.QuotaFromFloat(float64(source) * node.RebateRatePercent / 100)
		if amount <= 0 {
			break
		}
		if i == 0 {
			remaining -= amount
		} else {
			cuts[len(cuts)-1].Amount -= amount
		}
		counterparty := consumerUserId
		if i+1 < len(affIds) {
			if nextNode, ok := nodesMap[affIds[i+1]]; ok && nextNode != nil {
				counterparty = nextNode.OwnerUserId
			}
		}
		cuts = append(cuts, affiliateCut{
			AgentId:            node.Id,
			CounterpartyUserId: counterparty,
			Amount:             amount,
		})
		pool = amount
	}

	return filterPositiveCuts(cuts), remaining
}

func filterPositiveCuts(cuts []affiliateCut) []affiliateCut {
	filtered := cuts[:0]
	for _, cut := range cuts {
		if cut.Amount > 0 {
			filtered = append(filtered, cut)
		}
	}
	return filtered
}
