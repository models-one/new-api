package operation_setting

import (
	"net"
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// DefaultAgentServerTarget 商户自定义域名默认 CNAME 解析目标域名（管理员可在后台修改）。
const DefaultAgentServerTarget = "models.one"

// AgentSetting 无限多级代理与商户体系配置。
type AgentSetting struct {
	Enabled bool `json:"enabled"` // 总开关，默认关闭

	// ServerTarget 商户绑定自有域名时展示的平台解析目标（推荐 CNAME 目标域名，默认 models.one；亦兼容填 IP）。
	ServerTarget string `json:"server_target"`

	// CostRaiseDelayHours 上级抬高下级进货价的生效延迟（小时）。
	// 抬价必须给下级留出调价窗口，否则下级会在毫无预警的情况下开始倒贴。
	CostRaiseDelayHours int `json:"cost_raise_delay_hours"`

	// EarningsWindowHours 消费分润的聚合窗口（小时）。窗口内同一 (代理, 客户) 只累加一行，
	// 避免无限多级深链路下每笔请求产生大量账本写入。
	EarningsWindowHours int `json:"earnings_window_hours"`

	// MinWithdrawQuota 单次提现的最小额度（内部 Quota 单位），0 表示不限制。
	MinWithdrawQuota int `json:"min_withdraw_quota"`
}

var agentSetting = AgentSetting{
	Enabled:             false,
	ServerTarget:        DefaultAgentServerTarget,
	CostRaiseDelayHours: 72,
	EarningsWindowHours: 1,
	MinWithdrawQuota:    0,
}

func init() {
	config.GlobalConfig.Register("agent_setting", &agentSetting)
}

func GetAgentSetting() *AgentSetting {
	return &agentSetting
}

// NormalizeAgentServerTarget 规整管理员填写的解析目标（自动剥离 http(s)://、端口、路径与首尾空白/尾点）。
func NormalizeAgentServerTarget(raw string) string {
	target := strings.TrimSpace(strings.ToLower(raw))
	target = strings.TrimPrefix(target, "https://")
	target = strings.TrimPrefix(target, "http://")
	if idx := strings.IndexAny(target, "/?#\\"); idx >= 0 {
		target = target[:idx]
	}
	if h, _, err := net.SplitHostPort(target); err == nil {
		target = h
	}
	return strings.TrimSuffix(strings.TrimSpace(target), ".")
}

// GetAgentServerTarget 返回供商户 DNS CNAME/A 解析的目标地址；未填写时默认返回 models.one。
func GetAgentServerTarget() string {
	target := NormalizeAgentServerTarget(agentSetting.ServerTarget)
	if target == "" {
		return DefaultAgentServerTarget
	}
	return target
}

// GetAgentCostRaiseDelayHours 返回抬价生效延迟，配置异常时回落到默认的 72 小时。
func GetAgentCostRaiseDelayHours() int {
	if agentSetting.CostRaiseDelayHours <= 0 {
		return 72
	}
	return agentSetting.CostRaiseDelayHours
}

// GetAgentEarningsWindowHours 返回分润聚合窗口小时数，最小 1 小时。
func GetAgentEarningsWindowHours() int {
	if agentSetting.EarningsWindowHours <= 0 {
		return 1
	}
	return agentSetting.EarningsWindowHours
}
