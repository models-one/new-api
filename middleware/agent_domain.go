package middleware

import (
	"errors"
	"net"
	"strings"
	"sync"

	"gorm.io/gorm"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const agentDomainCacheTTLSeconds int64 = 60

type agentDomainCacheEntry struct {
	agentId   int // 0 表示该域名不属于任何已验证商户，负缓存防穿透
	expiresAt int64
}

var (
	agentDomainCacheMu sync.RWMutex
	agentDomainCache   = map[string]agentDomainCacheEntry{}
)

// InvalidateAgentDomainCache 在绑定、解绑、验证域名、更新品牌或冻结/解冻商户后清空解析缓存。
func InvalidateAgentDomainCache() {
	agentDomainCacheMu.Lock()
	agentDomainCache = map[string]agentDomainCacheEntry{}
	agentDomainCacheMu.Unlock()
}

// AgentDomainResolver 按请求 Host 解析已验证白标商户域名，命中则将商户 agent_id 注入 context。
func AgentDomainResolver() func(c *gin.Context) {
	return func(c *gin.Context) {
		host := normalizeHost(c.Request.Host)
		if host != "" {
			if agentId := resolveAgentIdByHost(host); agentId > 0 {
				common.SetContextKey(c, constant.ContextKeyAgentId, agentId)
			}
		}
		c.Next()
	}
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}

func resolveAgentIdByHost(host string) int {
	now := common.GetTimestamp()
	agentDomainCacheMu.RLock()
	entry, ok := agentDomainCache[host]
	agentDomainCacheMu.RUnlock()
	if ok && entry.expiresAt > now {
		return entry.agentId
	}

	if model.DB == nil {
		return 0
	}
	row, err := model.GetVerifiedAgentDomain(host)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		// 数据库瞬时错误不写负缓存，防止白标品牌与域名隔离在 TTL 内静默降级。
		return 0
	}
	agentId := 0
	if row != nil {
		agentId = row.AgentId
	}
	agentDomainCacheMu.Lock()
	agentDomainCache[host] = agentDomainCacheEntry{agentId: agentId, expiresAt: now + agentDomainCacheTTLSeconds}
	agentDomainCacheMu.Unlock()
	return agentId
}
