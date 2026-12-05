package model

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 分润钱包流水来源。
const (
	AgentEarningSourceTierMarkup      = "tier_markup"       // 逐级批发差价
	AgentEarningSourceAffiliateRebate = "affiliate_rebate"  // 推广分销返佣
	AgentLedgerSourceWithdraw         = "withdraw"          // 申请提现冻结
	AgentLedgerSourceWithdrawRefund   = "withdraw_refund"   // 提现驳回退回
	AgentLedgerSourceTransferToQuota  = "transfer_to_quota" // 分润转入自身消费/划转余额
)

const (
	AgentLedgerDirectionCredit = "credit"
	AgentLedgerDirectionDebit  = "debit"
)

// AgentEarningsOutbox 消费分润的聚合入账队列。
//
// 同一 (代理, 客户, 时间窗) 只有一行，靠 upsert 累加 Amount，避免无限多级深链路下每请求写放大。
type AgentEarningsOutbox struct {
	Id             int    `json:"id" gorm:"primaryKey;autoIncrement"`
	AgentId        int    `json:"agent_id" gorm:"not null;index:idx_agent_outbox_pending,priority:2"`
	FromUserId     int    `json:"from_user_id" gorm:"type:int;default:0;index"`
	Amount         int    `json:"amount" gorm:"type:int;not null"`
	CreditedQuota  int    `json:"credited_quota" gorm:"type:int;default:0"`
	Source         string `json:"source" gorm:"type:varchar(40);not null"`
	RefType        string `json:"ref_type" gorm:"type:varchar(40)"`
	RefId          string `json:"ref_id" gorm:"type:varchar(64)"`
	IdempotencyKey string `json:"idempotency_key" gorm:"type:varchar(128);not null;uniqueIndex"`
	CreatedAt      int64  `json:"created_at" gorm:"autoCreateTime;column:created_at;index:idx_agent_outbox_pending,priority:1"`
	UpdatedAt      int64  `json:"updated_at" gorm:"autoUpdateTime;column:updated_at"`
}

func (AgentEarningsOutbox) TableName() string {
	return "agent_earnings_outbox"
}

// AgentLedger 代理/商户分润钱包（Agent.EarningQuota）的资金流水，永久保留。
type AgentLedger struct {
	Id                 int    `json:"id" gorm:"primaryKey;autoIncrement"`
	AgentId            int    `json:"agent_id" gorm:"not null;index:idx_agent_ledger_agent,priority:1"`
	OwnerUserId        int    `json:"owner_user_id" gorm:"not null;index"`
	CounterpartyUserId int    `json:"counterparty_user_id" gorm:"type:int;default:0"`
	Direction          string `json:"direction" gorm:"type:varchar(10);not null"`
	Amount             int    `json:"amount" gorm:"type:int;not null"`
	BalanceAfter       int    `json:"balance_after" gorm:"type:int;default:0"`

	IsAggregated    bool `json:"is_aggregated"`
	AggregatedCount int  `json:"aggregated_count" gorm:"type:int;default:0"`

	Source         string `json:"source" gorm:"type:varchar(40);not null"`
	RefType        string `json:"ref_type" gorm:"type:varchar(40)"`
	RefId          string `json:"ref_id" gorm:"type:varchar(64)"`
	IdempotencyKey string `json:"idempotency_key" gorm:"type:varchar(128);not null;uniqueIndex"`
	Note           string `json:"note" gorm:"type:text"`
	CreatedAt      int64  `json:"created_at" gorm:"autoCreateTime;column:created_at;index:idx_agent_ledger_agent,priority:2"`
}

func (AgentLedger) TableName() string {
	return "agent_ledger"
}

// AccumulateAgentEarnings 把一笔分润累加进当前时间窗的聚合行。
func AccumulateAgentEarnings(row *AgentEarningsOutbox) error {
	if row == nil || row.Amount <= 0 {
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "idempotency_key"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"amount":     gorm.Expr("agent_earnings_outbox.amount + ?", row.Amount),
			"updated_at": common.GetTimestamp(),
		}),
	}).Create(row).Error
}

// ListUncreditedAgentEarnings 取还有未入账增量的聚合行，按 agent_id 升序加锁以避免死锁。
func ListUncreditedAgentEarnings(limit int) ([]*AgentEarningsOutbox, error) {
	var rows []*AgentEarningsOutbox
	err := DB.Where("credited_quota < amount").
		Order("agent_id ASC, id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// CreditAgentEarnings 结算一行聚合分润的未入账增量（CAS 幂等）。
func CreditAgentEarnings(row *AgentEarningsOutbox, ownerUserId int) (int, error) {
	if row == nil {
		return 0, errors.New("分润记录为空")
	}
	delta := row.Amount - row.CreditedQuota
	if delta <= 0 {
		return 0, nil
	}

	credited := 0
	err := DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&AgentEarningsOutbox{}).
			Where("id = ? AND credited_quota = ?", row.Id, row.CreditedQuota).
			Updates(map[string]interface{}{
				"credited_quota": row.CreditedQuota + delta,
				"updated_at":     common.GetTimestamp(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}

		if err := tx.Model(&Agent{}).Where("id = ?", row.AgentId).Updates(map[string]interface{}{
			"earning_quota":         gorm.Expr("earning_quota + ?", delta),
			"history_earning_quota": gorm.Expr("history_earning_quota + ?", delta),
		}).Error; err != nil {
			return err
		}

		var balanceAfter int
		if err := tx.Model(&Agent{}).Select("earning_quota").
			Where("id = ?", row.AgentId).Scan(&balanceAfter).Error; err != nil {
			return err
		}

		if err := tx.Create(&AgentLedger{
			AgentId:            row.AgentId,
			OwnerUserId:        ownerUserId,
			CounterpartyUserId: row.FromUserId,
			Direction:          AgentLedgerDirectionCredit,
			Amount:             delta,
			BalanceAfter:       balanceAfter,
			IsAggregated:       true,
			Source:             row.Source,
			RefType:            row.RefType,
			RefId:              row.RefId,
			IdempotencyKey:     "credit:" + row.IdempotencyKey + ":" + strconv.Itoa(row.CreditedQuota+delta),
		}).Error; err != nil {
			return err
		}
		credited = delta
		return nil
	})
	return credited, err
}

// TransferAgentEarningToUserQuota 将分润钱包可提现额度转入拥有者自身的 users.quota（可用于自用或划转给子用户）。
func TransferAgentEarningToUserQuota(agentId int, amount int, ip string) (earningAfter int, userQuotaAfter int, err error) {
	if amount <= 0 {
		return 0, 0, errors.New("划转额度必须大于 0")
	}
	var ownerUserId int
	err = DB.Transaction(func(tx *gorm.DB) error {
		locked, err := LockAgentForUpdate(tx, agentId)
		if err != nil {
			return err
		}
		if locked.EarningQuota < amount {
			return errors.New("可提现分润余额不足")
		}
		ownerUserId = locked.OwnerUserId

		var owner User
		if err := lockForUpdate(tx).First(&owner, "id = ?", locked.OwnerUserId).Error; err != nil {
			return err
		}

		earningAfter = locked.EarningQuota - amount
		userQuotaAfter = owner.Quota + amount

		if err := tx.Model(&Agent{}).Where("id = ?", locked.Id).Update("earning_quota", earningAfter).Error; err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", owner.Id).Update("quota", userQuotaAfter).Error; err != nil {
			return err
		}

		ledgerRow := &AgentLedger{
			AgentId:        locked.Id,
			OwnerUserId:    locked.OwnerUserId,
			Direction:      AgentLedgerDirectionDebit,
			Amount:         amount,
			BalanceAfter:   earningAfter,
			Source:         AgentLedgerSourceTransferToQuota,
			RefType:        "user_quota",
			RefId:          strconv.Itoa(owner.Id),
			IdempotencyKey: fmt.Sprintf("transfer_quota:%d:%d:%s", locked.Id, common.GetTimestamp(), common.GetRandomString(8)),
			Note:           "分润转入自身可用余额",
		}
		if err := tx.Create(ledgerRow).Error; err != nil {
			return err
		}

		return RecordAgentAudit(tx, &AgentAuditLog{
			AgentId:        locked.Id,
			OperatorUserId: locked.OwnerUserId,
			Action:         AgentAuditActionTransferToQuota,
			TargetType:     "user",
			TargetId:       strconv.Itoa(owner.Id),
			OldValue:       strconv.Itoa(locked.EarningQuota),
			NewValue:       strconv.Itoa(earningAfter),
			Ip:             ip,
			Note:           fmt.Sprintf("transfer %d earning_quota to user.quota", amount),
		})
	})
	if err != nil {
		return 0, 0, err
	}
	syncCreditUserQuotaCache(ownerUserId, amount, "agent_earning_to_quota")
	return earningAfter, userQuotaAfter, nil
}

// SumAgentSettledEarnings 汇总某代理已入账的分润总额，用于对账。
func SumAgentSettledEarnings(agentId int) (int, error) {
	var total int
	err := DB.Model(&AgentLedger{}).
		Where("agent_id = ? AND direction = ?", agentId, AgentLedgerDirectionCredit).
		Select("COALESCE(SUM(amount), 0)").Scan(&total).Error
	return total, err
}

// ListAgentLedger 分页取某代理的资金流水。
func ListAgentLedger(agentId, offset, limit int) ([]*AgentLedger, error) {
	var rows []*AgentLedger
	err := DB.Where("agent_id = ?", agentId).
		Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, err
}
