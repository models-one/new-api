package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var (
	ErrAgentNotFound          = errors.New("当前账号不是商户或代理")
	ErrAgentInactive          = errors.New("当前商户或代理已被冻结或终止")
	ErrAgentOwnerTaken        = errors.New("该用户已经是商户或代理")
	ErrAgentTargetNotMine     = errors.New("只能把自己名下的用户开通为下级")
	ErrAgentTargetInvalid     = errors.New("目标用户不可用")
	ErrAgentTypeInvalid       = errors.New("代理类型不合法")
	ErrAgentTypeNotAllowed    = errors.New("推广型代理只能开通推广型下级")
	ErrAgentNameRequired      = errors.New("名称不能为空")
	ErrAgentRebateRateInvalid = errors.New("返佣比例必须在 0 到 100 之间")
	ErrAgentNotAffiliate      = errors.New("仅推广型代理可设置返佣比例")
)

const agentNameMaxLen = 100

// GetOwnedAgent 返回该用户拥有的商户/代理节点。非代理返回 ErrAgentNotFound。
func GetOwnedAgent(userId int) (*model.Agent, error) {
	agent, err := model.GetAgentByOwnerUserId(userId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	return agent, nil
}

// ListChildAgents 返回调用者的直接下级（严守逐级可见性边界）。
func ListChildAgents(operatorUserId int) (*model.Agent, []*model.Agent, error) {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return nil, nil, err
	}
	children, err := model.ListDirectChildAgents(agent.Id)
	if err != nil {
		return nil, nil, err
	}
	return agent, children, nil
}

type CreateAgentInput struct {
	OperatorUserId int
	TargetUserId   int
	Type           string
	Name           string
	Ip             string
}

// findEnclosingResellerAgentId 沿祖先链向上找到最近的经销型（商户）节点 id；若整条链挂在主站下则返回 0。
// 用于推广型代理（无独立域名）判断其邀请来的用户是否归属同一商户站点。
func findEnclosingResellerAgentId(agent *model.Agent) (int, error) {
	if agent == nil {
		return 0, nil
	}
	if agent.Type == model.AgentTypeReseller {
		return agent.Id, nil
	}
	ancestorIds := model.ParseAgentPath(agent.AgentPath)
	if len(ancestorIds) == 0 {
		return 0, nil
	}
	ancestors, err := model.GetAgentsByIds(ancestorIds)
	if err != nil {
		return 0, err
	}
	for i := len(ancestorIds) - 1; i >= 0; i-- {
		if node, ok := ancestors[ancestorIds[i]]; ok && node.Type == model.AgentTypeReseller {
			return node.Id, nil
		}
	}
	return 0, nil
}

// CreateSubAgent 由上级商户/代理的拥有者开通一个直接下级（支持无限多级）。
func CreateSubAgent(in CreateAgentInput) (*model.Agent, error) {
	parent, err := GetOwnedAgent(in.OperatorUserId)
	if err != nil {
		return nil, err
	}
	if parent.Status != model.AgentStatusActive {
		return nil, ErrAgentInactive
	}
	// 推广型代理无独立站点与定价权，只能继续向下发展推广型下级（无限级裂变）。
	if parent.Type == model.AgentTypeAffiliate && in.Type != model.AgentTypeAffiliate {
		return nil, ErrAgentTypeNotAllowed
	}
	return createAgent(in, parent)
}

// CreatePlatformAgent 由管理员开通平台直属一级商户/代理（ParentAgentId = 0）。
func CreatePlatformAgent(in CreateAgentInput) (*model.Agent, error) {
	return createAgent(in, nil)
}

func createAgent(in CreateAgentInput, parent *model.Agent) (*model.Agent, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, ErrAgentNameRequired
	}
	if len([]rune(name)) > agentNameMaxLen {
		return nil, fmt.Errorf("名称不能超过 %d 个字符", agentNameMaxLen)
	}
	if !model.IsValidAgentType(in.Type) {
		return nil, ErrAgentTypeInvalid
	}
	if err := model.ValidateAgentPlacement(0, parent); err != nil {
		return nil, err
	}

	target, err := model.GetUserById(in.TargetUserId, false)
	if err != nil {
		return nil, ErrAgentTargetInvalid
	}
	if target.Status != common.UserStatusEnabled || target.Role != common.RoleCommonUser {
		return nil, ErrAgentTargetInvalid
	}

	// 归属校验：
	// 1. 平台开一级节点：目标必须是主站直属用户（ParentAgentId == 0）；
	// 2. 商户（reseller）开下级：目标必须归属在该商户站点名下（target.ParentAgentId == parent.Id）；
	// 3. 推广代理（affiliate）开下级推广员：推广代理无独立域名，目标用户在所属上级站点注册且由当前推广代理本人邀请（target.InviterId == parent.OwnerUserId）。
	if parent == nil {
		if target.ParentAgentId != 0 {
			return nil, ErrAgentTargetNotMine
		}
	} else if parent.Type == model.AgentTypeReseller {
		if target.ParentAgentId != parent.Id {
			return nil, ErrAgentTargetNotMine
		}
	} else {
		enclosingResellerId, err := findEnclosingResellerAgentId(parent)
		if err != nil {
			return nil, err
		}
		if target.ParentAgentId != enclosingResellerId || target.InviterId != parent.OwnerUserId {
			return nil, ErrAgentTargetNotMine
		}
	}

	agent := &model.Agent{
		OwnerUserId:    target.Id,
		AgentPath:      model.BuildAgentPath(parent),
		Type:           in.Type,
		Name:           name,
		Status:         model.AgentStatusActive,
		PricingVersion: 1,
	}
	if parent != nil {
		agent.ParentAgentId = parent.Id
		agent.Level = parent.Level + 1
		if parent.RootAgentId > 0 {
			agent.RootAgentId = parent.RootAgentId
		} else {
			agent.RootAgentId = parent.Id
		}
	}

	err = model.DB.Transaction(func(tx *gorm.DB) error {
		taken, err := model.AgentOwnerTaken(tx, target.Id)
		if err != nil {
			return err
		}
		if taken {
			return ErrAgentOwnerTaken
		}
		if err := model.CreateAgentWithTx(tx, agent); err != nil {
			return err
		}
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId:        agent.Id,
			OperatorUserId: in.OperatorUserId,
			Action:         model.AgentAuditActionCreate,
			TargetType:     "user",
			TargetId:       fmt.Sprintf("%d", target.Id),
			NewValue:       fmt.Sprintf("type=%s parent_agent_id=%d level=%d", agent.Type, agent.ParentAgentId, agent.Level),
			Ip:             in.Ip,
		})
	})
	if err != nil {
		return nil, err
	}
	InvalidateAgentPricingCache()
	return agent, nil
}

// SetChildAffiliateRebateRate 上级给直接推广型下级设置抽佣比例（0~100%）。
func SetChildAffiliateRebateRate(operatorUserId, childAgentId int, ratePercent float64) error {
	if ratePercent < 0 || ratePercent > 100 {
		return ErrAgentRebateRateInvalid
	}
	parent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return err
	}
	if parent.Status != model.AgentStatusActive {
		return ErrAgentInactive
	}
	child, err := model.GetAgentById(childAgentId)
	if err != nil || child.ParentAgentId != parent.Id {
		return ErrAgentChildNotMine
	}
	if child.Type != model.AgentTypeAffiliate {
		return ErrAgentNotAffiliate
	}
	return writeAffiliateRebateRate(operatorUserId, child, ratePercent)
}

// SetPlatformAffiliateRebateRate 管理员给平台直属推广型代理设置抽佣比例。
func SetPlatformAffiliateRebateRate(operatorUserId, agentId int, ratePercent float64) error {
	if ratePercent < 0 || ratePercent > 100 {
		return ErrAgentRebateRateInvalid
	}
	agent, err := model.GetAgentById(agentId)
	if err != nil {
		return ErrAgentNotFound
	}
	if agent.ParentAgentId != 0 {
		return ErrAgentNotPlatformTop
	}
	if agent.Type != model.AgentTypeAffiliate {
		return ErrAgentNotAffiliate
	}
	return writeAffiliateRebateRate(operatorUserId, agent, ratePercent)
}

func writeAffiliateRebateRate(operatorUserId int, target *model.Agent, ratePercent float64) error {
	oldVal := fmt.Sprintf("%.4f", target.RebateRatePercent)
	newVal := fmt.Sprintf("%.4f", ratePercent)
	return model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Agent{}).Where("id = ?", target.Id).
			Update("rebate_rate_percent", ratePercent).Error; err != nil {
			return err
		}
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId:        target.Id,
			OperatorUserId: operatorUserId,
			Action:         model.AgentAuditActionSetRebateRate,
			TargetType:     "affiliate_rebate",
			TargetId:       strconv.Itoa(target.Id),
			OldValue:       oldVal,
			NewValue:       newVal,
		})
	})
}
