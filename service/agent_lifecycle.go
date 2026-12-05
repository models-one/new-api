package service

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var (
	ErrAgentPromoteNotFrozen = errors.New("只有被冻结的代理才能做上提接管")
	ErrAgentAlreadyFrozen    = errors.New("代理已处于冻结状态")
)

// FreezeAgentSubtree 冻结一个商户/代理及其整棵子树。
func FreezeAgentSubtree(operatorUserId, agentId int, note string) (int, error) {
	agent, err := model.GetAgentById(agentId)
	if err != nil {
		return 0, ErrAgentNotFound
	}
	if agent.Status == model.AgentStatusFrozen {
		return 0, ErrAgentAlreadyFrozen
	}
	affected := 0
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		n, err := model.SetAgentSubtreeStatus(tx, agent, model.AgentStatusFrozen)
		if err != nil {
			return err
		}
		affected = n
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId: agent.Id, OperatorUserId: operatorUserId,
			Action: model.AgentAuditActionFreeze, TargetType: "agent",
			TargetId: strconv.Itoa(agent.Id),
			NewValue: fmt.Sprintf("frozen subtree count=%d", n),
			Note:     note,
		})
	})
	if err != nil {
		return 0, err
	}
	InvalidateAgentPricingCache()
	InvalidateAgentDomainCacheHook()
	return affected, nil
}

// UnfreezeAgentSubtree 解冻一个商户/代理及其整棵子树。
func UnfreezeAgentSubtree(operatorUserId, agentId int, note string) (int, error) {
	agent, err := model.GetAgentById(agentId)
	if err != nil {
		return 0, ErrAgentNotFound
	}
	affected := 0
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		n, err := model.SetAgentSubtreeStatus(tx, agent, model.AgentStatusActive)
		if err != nil {
			return err
		}
		affected = n
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId: agent.Id, OperatorUserId: operatorUserId,
			Action: model.AgentAuditActionUnfreeze, TargetType: "agent",
			TargetId: strconv.Itoa(agent.Id),
			NewValue: fmt.Sprintf("active subtree count=%d", n), Note: note,
		})
	})
	if err != nil {
		return 0, err
	}
	InvalidateAgentPricingCache()
	InvalidateAgentDomainCacheHook()
	return affected, nil
}

// PromoteFrozenAgentChildren 把被冻结代理的直接下级连同其任意深度子树上提到其上级名下。
func PromoteFrozenAgentChildren(operatorUserId, agentId int, note string) (int, error) {
	frozen, err := model.GetAgentById(agentId)
	if err != nil {
		return 0, ErrAgentNotFound
	}
	if frozen.Status != model.AgentStatusFrozen {
		return 0, ErrAgentPromoteNotFrozen
	}
	children, err := model.ListDirectChildAgents(frozen.Id)
	if err != nil {
		return 0, err
	}
	if len(children) == 0 {
		return 0, nil
	}

	var newParent *model.Agent
	if frozen.ParentAgentId > 0 {
		newParent, err = model.GetAgentById(frozen.ParentAgentId)
		if err != nil {
			return 0, err
		}
	}

	promoted := 0
	updatedUserIds := make([]int, 0, len(children))
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		for _, child := range children {
			ownerUid, err := model.ReparentAgentSubtree(tx, child, newParent)
			if err != nil {
				return err
			}
			if ownerUid > 0 {
				updatedUserIds = append(updatedUserIds, ownerUid)
			}
			promoted++
			if err := model.RecordAgentAudit(tx, &model.AgentAuditLog{
				AgentId: child.Id, OperatorUserId: operatorUserId,
				Action: model.AgentAuditActionPromote, TargetType: "agent",
				TargetId: strconv.Itoa(child.Id),
				OldValue: fmt.Sprintf("parent=%d", frozen.Id),
				NewValue: fmt.Sprintf("parent=%d", frozen.ParentAgentId),
				Note:     note,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, uid := range updatedUserIds {
		_ = model.PublishUserAuthCache(uid)
	}
	InvalidateAgentPricingCache()
	return promoted, nil
}
