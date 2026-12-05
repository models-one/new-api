package model

import (
	"errors"

	"gorm.io/gorm"
)

// 商户/多级代理体系的高危操作审计类型。
const (
	AgentAuditActionCreate          = "create"            // 开通下级商户/代理
	AgentAuditActionSetChildCost    = "set_child_cost"    // 给下级设进货价
	AgentAuditActionSetSell         = "set_sell"          // 设自己的终端售价
	AgentAuditActionSetRebateRate   = "set_rebate"        // 给推广型下级设返佣比例
	AgentAuditActionFreeze          = "freeze"            // 冻结（含子树）
	AgentAuditActionUnfreeze        = "unfreeze"          // 解冻（含子树）
	AgentAuditActionPromote         = "promote"           // 上提接管：把被冻结节点的直接下级挂到上级名下
	AgentAuditActionBindDomain      = "bind_domain"       // 绑定白标域名
	AgentAuditActionUnbindDomain    = "unbind_domain"     // 解绑白标域名
	AgentAuditActionUpdateBranding  = "update_branding"   // 更新站点品牌/公告/外链
	AgentAuditActionUploadLogo      = "upload_logo"       // 上传站点 Logo
	AgentAuditActionPayToUser       = "pay_to_user"       // 商户向名下子用户划转充值
	AgentAuditActionRefundFromUser  = "refund_from_user"  // 商户从名下子用户扣回额度
	AgentAuditActionTransferToQuota = "transfer_to_quota" // 分润转入自身可用余额
	AgentAuditActionWithdrawAudit   = "withdraw_audit"    // 提现申请与审核
)

// AgentAuditLog 商户/代理体系操作审计。
type AgentAuditLog struct {
	Id             int    `json:"id" gorm:"primaryKey;autoIncrement"`
	AgentId        int    `json:"agent_id" gorm:"not null;index:idx_agent_audit_agent,priority:1"`
	OperatorUserId int    `json:"operator_user_id" gorm:"type:int;default:0;index"`
	Action         string `json:"action" gorm:"type:varchar(40);not null;index"`
	TargetType     string `json:"target_type" gorm:"type:varchar(40)"`
	TargetId       string `json:"target_id" gorm:"type:varchar(64)"`
	OldValue       string `json:"old_value" gorm:"type:text"`
	NewValue       string `json:"new_value" gorm:"type:text"`
	Ip             string `json:"ip" gorm:"type:varchar(64)"`
	Note           string `json:"note" gorm:"type:text"`
	CreatedAt      int64  `json:"created_at" gorm:"autoCreateTime;column:created_at;index:idx_agent_audit_agent,priority:2"`
}

func (AgentAuditLog) TableName() string {
	return "agent_audit_logs"
}

// RecordAgentAudit 写一条操作审计。
func RecordAgentAudit(tx *gorm.DB, log *AgentAuditLog) error {
	if log == nil {
		return errors.New("审计记录为空")
	}
	if tx == nil {
		tx = DB
	}
	return tx.Create(log).Error
}
