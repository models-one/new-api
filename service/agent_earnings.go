package service

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bytedance/gopkg/util/gopool"
)

const (
	agentSettleTickInterval = 1 * time.Minute
	agentSettleBatchSize    = 500
)

var (
	agentSettleOnce    sync.Once
	agentSettleRunning atomic.Bool
)

// RecordAgentConsumeEarnings 按无限多级链路逐级计提一笔消费的分润。
// 仅对钱包额度扣费（非订阅套餐）生效。
func RecordAgentConsumeEarnings(relayInfo *relaycommon.RelayInfo, quota int) {
	if relayInfo == nil || quota <= 0 {
		return
	}
	if relayInfo.BillingSource == BillingSourceSubscription {
		return
	}
	chain := relayInfo.AgentPricing
	if chain == nil || !chain.Applies || chain.PaidRate <= 0 {
		return
	}

	windowStart := currentAgentEarningsWindow()
	margins := chain.LevelMargins()
	for i, margin := range margins {
		if margin.CostRate <= 0 {
			continue
		}
		amount := common.QuotaFromFloat(float64(quota) * margin.CostRate / chain.PaidRate)
		if amount <= 0 {
			continue
		}
		// 严格逐级隔离：上级代理只记录其直接下级代理拥有者为结算对手，绝不向上暴露下下级终端客户身份。
		directCounterparty := relayInfo.UserId
		if i+1 < len(chain.Ancestors) && chain.Ancestors[i+1].OwnerUserId > 0 {
			directCounterparty = chain.Ancestors[i+1].OwnerUserId
		}
		cuts, agentShare := splitAffiliateRebate(margin.AgentId, amount, relayInfo.UserId)
		for _, cut := range cuts {
			cp := cut.CounterpartyUserId
			if cp <= 0 {
				cp = directCounterparty
			}
			accumulateAgentEarning(cut.AgentId, cp, cut.Amount, windowStart,
				model.AgentEarningSourceAffiliateRebate, "aff")
		}
		accumulateAgentEarning(margin.AgentId, directCounterparty, agentShare, windowStart,
			model.AgentEarningSourceTierMarkup, "tier")
	}
}

// RecordAgentTaskEarnings 在异步任务（视频/绘画等）终态成功且完成差额重算后，按提交时冻结的链路快照计提最终实扣额度的分润。
// 失败退款任务不会调用本方法，杜绝异步失败刷佣漏洞。
func RecordAgentTaskEarnings(task *model.Task) {
	if task == nil || task.Quota <= 0 || task.UserId <= 0 {
		return
	}
	if task.PrivateData.BillingSource == BillingSourceSubscription || task.PrivateData.SubscriptionId > 0 {
		return
	}
	info := &relaycommon.RelayInfo{
		UserId:        task.UserId,
		UsingGroup:    task.Group,
		BillingSource: task.PrivateData.BillingSource,
	}
	if bc := task.PrivateData.BillingContext; bc != nil && bc.AgentPricing != nil {
		info.AgentPricing = bc.AgentPricing
	} else {
		EnsureAgentPricing(info)
	}
	RecordAgentConsumeEarnings(info, task.Quota)
}

// RecordAgentMidjourneyEarnings 在异步 Midjourney 任务轮询终态成功时计提多级代理分润。
func RecordAgentMidjourneyEarnings(task *model.Midjourney) {
	if task == nil || task.Quota <= 0 || task.UserId <= 0 {
		return
	}
	user, err := model.GetUserById(task.UserId, false)
	if err != nil || user == nil {
		return
	}
	group := user.Group
	if group == "" {
		group = "default"
	}
	info := &relaycommon.RelayInfo{
		UserId:     task.UserId,
		UsingGroup: group,
	}
	EnsureAgentPricing(info)
	RecordAgentConsumeEarnings(info, task.Quota)
}

func accumulateAgentEarning(agentId, fromUserId, amount int, windowStart int64, source, keyPrefix string) {
	if amount <= 0 {
		return
	}
	row := &model.AgentEarningsOutbox{
		AgentId:        agentId,
		FromUserId:     fromUserId,
		Amount:         amount,
		Source:         source,
		RefType:        "consume_window",
		RefId:          fmt.Sprintf("%d:%d", fromUserId, windowStart),
		IdempotencyKey: fmt.Sprintf("%s:%d:%d:%d", keyPrefix, agentId, fromUserId, windowStart),
	}
	if err := model.AccumulateAgentEarnings(row); err != nil {
		logger.LogError(nil, fmt.Sprintf("代理分润计提失败 agent=%d: %v", agentId, err))
	}
}

func currentAgentEarningsWindow() int64 {
	windowSeconds := int64(operation_setting.GetAgentEarningsWindowHours()) * 3600
	now := common.GetTimestamp()
	return now - now%windowSeconds
}

// StartAgentEarningsSettleTask 周期性把聚合分润入账到代理的分润钱包。
func StartAgentEarningsSettleTask() {
	agentSettleOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			logger.LogInfo(context.Background(),
				fmt.Sprintf("agent earnings settle task started: tick=%s", agentSettleTickInterval))
			ticker := time.NewTicker(agentSettleTickInterval)
			defer ticker.Stop()
			SettleAgentEarningsOnce()
			for range ticker.C {
				SettleAgentEarningsOnce()
			}
		})
	})
}

// SettleAgentEarningsOnce 跑一轮结算，返回入账的额度与行数。
func SettleAgentEarningsOnce() (int, int) {
	if !agentSettleRunning.CompareAndSwap(false, true) {
		return 0, 0
	}
	defer agentSettleRunning.Store(false)

	rows, err := model.ListUncreditedAgentEarnings(agentSettleBatchSize)
	if err != nil {
		logger.LogError(nil, fmt.Sprintf("读取待入账分润失败: %v", err))
		return 0, 0
	}

	if applied, err := ApplyDueAgentCostRates(); err != nil {
		logger.LogError(nil, fmt.Sprintf("应用到期调价失败: %v", err))
	} else if applied > 0 {
		logger.LogInfo(context.Background(), fmt.Sprintf("已生效代理调价 %d 条", applied))
	}

	owners := map[int]int{}
	totalQuota, totalRows := 0, 0
	for _, row := range rows {
		ownerUserId, ok := owners[row.AgentId]
		if !ok {
			agent, err := model.GetAgentById(row.AgentId)
			if err != nil {
				logger.LogError(nil, fmt.Sprintf("分润入账找不到代理 agent=%d: %v", row.AgentId, err))
				continue
			}
			ownerUserId = agent.OwnerUserId
			owners[row.AgentId] = ownerUserId
		}
		credited, err := model.CreditAgentEarnings(row, ownerUserId)
		if err != nil {
			logger.LogError(nil, fmt.Sprintf("分润入账失败 outbox=%d: %v", row.Id, err))
			continue
		}
		if credited > 0 {
			totalQuota += credited
			totalRows++
		}
	}
	return totalQuota, totalRows
}
