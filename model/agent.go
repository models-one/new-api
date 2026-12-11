package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// 代理/商户状态。持有资金账本，任何情况下都不做物理删除，只在这三个状态间流转。
const (
	AgentStatusActive    = 1 // 正常
	AgentStatusFrozen    = 2 // 冻结：拒绝新请求，账本保留，停止计提分润
	AgentStatusSuspended = 3 // 终止：已结清，仅留档
)

// 代理类型，二者互斥：
// - reseller（商户/经销型）：可绑定自有白标域名、管理子用户、设置分组售价，赚取进货价与售价差价，并可无限向下发展下级商户或推广代理；
// - affiliate（推广/分销型）：无独立站点，通过邀请码引流至上级站点，按比例从上级差价里逐级抽佣，同样可无限向下发展推广下级。
const (
	AgentTypeReseller  = "reseller"
	AgentTypeAffiliate = "affiliate"
)

const agentQueryBatchSize = 500

var (
	ErrAgentPathCycle          = errors.New("代理层级出现环")
	ErrSubUserTransferSelf     = errors.New("不能向自己划转额度")
	ErrSubUserNotBelongToAgent = errors.New("该用户不属于当前商户名下")
	ErrInsufficientUserQuota   = errors.New("可用额度不足")
)

// Agent 商户/代理节点。平台直属节点 ParentAgentId = 0，AgentPath = "/"，RootAgentId = 自身 Id。
//
// 为支持真正的「无限下级」，AgentPath 采用数据库 TEXT 类型（不设 varchar 长度限制，不挂裸 B-Tree 索引以兼容 MySQL），
// 同时通过 RootAgentId 索引将整棵子树的管理操作收敛到单棵根树内扫描，任意深度下均无路径截断或索引超长问题。
type Agent struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	OwnerUserId   int    `json:"owner_user_id" gorm:"not null;uniqueIndex"`
	ParentAgentId int    `json:"parent_agent_id" gorm:"type:int;default:0;index"`
	RootAgentId   int    `json:"root_agent_id" gorm:"type:int;default:0;index"`
	AgentPath     string `json:"agent_path" gorm:"type:text"` // 根→父，形如 "/1/7/23/..."，平台直属为 "/"，无层数上限
	Level         int    `json:"level" gorm:"type:int;default:0"`
	Type          string `json:"type" gorm:"type:varchar(16);index"`
	Name          string `json:"name" gorm:"type:varchar(100)"`
	Status        int    `json:"status" gorm:"type:int;default:1;index"`

	// PricingVersion 参与定价缓存版本控制。上级改价或子树变更时整体 +1。
	PricingVersion int64 `json:"pricing_version" gorm:"type:bigint;default:1"`

	// 分润收入独立于 users.quota：users.quota 做消费与子用户划转余额，
	// EarningQuota 做可提现分润钱包（也可主动转入自身 users.quota）。
	EarningQuota        int `json:"earning_quota" gorm:"type:int;default:0"`         // 当前可提现分润余额
	HistoryEarningQuota int `json:"history_earning_quota" gorm:"type:int;default:0"` // 累计分润收入
	WithdrawnQuota      int `json:"withdrawn_quota" gorm:"type:int;default:0"`       // 累计已提现

	// RebateRatePercent 仅对 AgentTypeAffiliate 生效：本节点从其引流消费利润中可抽取的百分比，由直接上级配置。
	RebateRatePercent float64 `json:"rebate_rate_percent" gorm:"type:decimal(7,4)"`

	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime;column:created_at"`
	UpdatedAt int64 `json:"updated_at" gorm:"autoUpdateTime;column:updated_at"`
}

func (Agent) TableName() string {
	return "agents"
}

func IsValidAgentType(t string) bool {
	return t == AgentTypeReseller || t == AgentTypeAffiliate
}

// BuildAgentPath 由父节点推出子节点的 agent_path。父为 nil 表示平台直属。支持无限深度。
func BuildAgentPath(parent *Agent) string {
	if parent == nil {
		return "/"
	}
	base := parent.AgentPath
	if base == "" {
		base = "/"
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + strconv.Itoa(parent.Id) + "/"
}

// ParseAgentPath 解析 agent_path 为祖先 id 列表，根在前、父在后。无层数限制。
func ParseAgentPath(path string) []int {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	ids := make([]int, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.Atoi(part)
		if err != nil || id <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// AgentPathContains 判断 agent_path 上是否已存在某个代理，用于建树与调树时防环。
func AgentPathContains(path string, agentId int) bool {
	if agentId <= 0 || path == "" {
		return false
	}
	return strings.Contains(path, "/"+strconv.Itoa(agentId)+"/")
}

// AgentSubtreePrefix 返回匹配某代理整棵子树的 LIKE 前缀（仅平台/管理员使用）。
func AgentSubtreePrefix(agent *Agent) string {
	if agent == nil {
		return ""
	}
	return BuildAgentPath(agent) + "%"
}

// ValidateAgentPlacement 校验一个代理挂到指定父节点下是否合法（防环，无深度上限以支持无限下级）。
// agentId 为 0 表示新建。
func ValidateAgentPlacement(agentId int, parent *Agent) error {
	path := BuildAgentPath(parent)
	if agentId > 0 {
		if parent != nil && parent.Id == agentId {
			return ErrAgentPathCycle
		}
		if AgentPathContains(path, agentId) {
			return ErrAgentPathCycle
		}
	}
	// 同时检查已有路径自身无重复节点环
	seen := make(map[int]struct{})
	for _, id := range ParseAgentPath(path) {
		if _, dup := seen[id]; dup {
			return ErrAgentPathCycle
		}
		seen[id] = struct{}{}
	}
	return nil
}

func subtreeScopeQuery(tx *gorm.DB, agent *Agent) *gorm.DB {
	if agent.RootAgentId > 0 {
		return tx.Where("root_agent_id = ? AND (id = ? OR agent_path LIKE ?)", agent.RootAgentId, agent.Id, AgentSubtreePrefix(agent))
	}
	return tx.Where("id = ? OR agent_path LIKE ?", agent.Id, AgentSubtreePrefix(agent))
}

func GetAgentById(id int) (*Agent, error) {
	if id <= 0 {
		return nil, errors.New("代理 id 为空")
	}
	var agent Agent
	if err := DB.First(&agent, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &agent, nil
}

func GetAgentByOwnerUserId(userId int) (*Agent, error) {
	if userId <= 0 {
		return nil, errors.New("用户 id 为空")
	}
	var agent Agent
	if err := DB.First(&agent, "owner_user_id = ?", userId).Error; err != nil {
		return nil, err
	}
	return &agent, nil
}

// GetAgentsByIds 分批取回整条链路上的代理，避免超深无限下级链路触发 SQL IN 参数上限。
func GetAgentsByIds(ids []int) (map[int]*Agent, error) {
	result := make(map[int]*Agent, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	for start := 0; start < len(ids); start += agentQueryBatchSize {
		end := start + agentQueryBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		var batch []*Agent
		if err := DB.Where("id IN ?", ids[start:end]).Find(&batch).Error; err != nil {
			return nil, err
		}
		for _, agent := range batch {
			result[agent.Id] = agent
		}
	}
	return result, nil
}

// GetAgentsByOwnerUserIds 批量按拥有者用户 id 查询代理记录。
func GetAgentsByOwnerUserIds(ownerUserIds []int) (map[int]*Agent, error) {
	result := make(map[int]*Agent, len(ownerUserIds))
	if len(ownerUserIds) == 0 {
		return result, nil
	}
	for start := 0; start < len(ownerUserIds); start += agentQueryBatchSize {
		end := start + agentQueryBatchSize
		if end > len(ownerUserIds) {
			end = len(ownerUserIds)
		}
		var batch []*Agent
		if err := DB.Where("owner_user_id IN ?", ownerUserIds[start:end]).Find(&batch).Error; err != nil {
			return nil, err
		}
		for _, agent := range batch {
			result[agent.OwnerUserId] = agent
		}
	}
	return result, nil
}

// GetAgentOwnerUsernames 批量取代理拥有者的用户名。
func GetAgentOwnerUsernames(ownerUserIds []int) (map[int]string, error) {
	result := make(map[int]string, len(ownerUserIds))
	if len(ownerUserIds) == 0 {
		return result, nil
	}
	for start := 0; start < len(ownerUserIds); start += agentQueryBatchSize {
		end := start + agentQueryBatchSize
		if end > len(ownerUserIds) {
			end = len(ownerUserIds)
		}
		var rows []struct {
			Id       int
			Username string
		}
		if err := DB.Model(&User{}).Select("id", "username").Where("id IN ?", ownerUserIds[start:end]).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.Id] = row.Username
		}
	}
	return result, nil
}

// AgentListFilter 管理端商户/代理列表的筛选条件。零值表示不筛选。
type AgentListFilter struct {
	Keyword       string // 匹配名称或拥有者用户名
	Status        int
	Type          string
	ParentAgentId int
	RootOnly      bool // true 时仅返回平台一级直属节点（parent_agent_id = 0）
}

// ListAgentsPaged 管理端分页列出代理/商户（仅超管可调）。
func ListAgentsPaged(filter AgentListFilter, offset, limit int) ([]*Agent, int64, error) {
	query := DB.Model(&Agent{})
	if filter.Status > 0 {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Type != "" {
		query = query.Where("type = ?", filter.Type)
	}
	if filter.ParentAgentId > 0 {
		query = query.Where("parent_agent_id = ?", filter.ParentAgentId)
	} else if filter.RootOnly {
		query = query.Where("parent_agent_id = 0")
	}
	if filter.Keyword != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(filter.Keyword)
		pattern := "%" + escaped + "%"
		var matchedOwnerIds []int
		if err := DB.Model(&User{}).
			Where("username LIKE ? ESCAPE '!'", pattern).
			Pluck("id", &matchedOwnerIds).Error; err != nil {
			return nil, 0, err
		}
		if len(matchedOwnerIds) > 0 {
			query = query.Where("name LIKE ? ESCAPE '!' OR owner_user_id IN ?", pattern, matchedOwnerIds)
		} else {
			query = query.Where("name LIKE ? ESCAPE '!'", pattern)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	agents := make([]*Agent, 0)
	if err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&agents).Error; err != nil {
		return nil, 0, err
	}
	return agents, total, nil
}

// ListDirectChildAgents 取直接下级。代理侧接口只能用这个以严守逐级可见性边界。
func ListDirectChildAgents(parentAgentId int) ([]*Agent, error) {
	var agents []*Agent
	err := DB.Where("parent_agent_id = ?", parentAgentId).Order("id ASC").Find(&agents).Error
	return agents, err
}

// CountDirectChildrenByAgentIds 批量统计各节点的直接下级代理数（仅用于超管后台下钻展示）。
func CountDirectChildrenByAgentIds(agentIds []int) (map[int]int64, error) {
	result := make(map[int]int64, len(agentIds))
	if len(agentIds) == 0 {
		return result, nil
	}
	for start := 0; start < len(agentIds); start += agentQueryBatchSize {
		end := start + agentQueryBatchSize
		if end > len(agentIds) {
			end = len(agentIds)
		}
		var rows []struct {
			ParentAgentId int
			Cnt           int64
		}
		if err := DB.Model(&Agent{}).
			Select("parent_agent_id, COUNT(1) AS cnt").
			Where("parent_agent_id IN ?", agentIds[start:end]).
			Group("parent_agent_id").
			Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			result[r.ParentAgentId] = r.Cnt
		}
	}
	return result, nil
}

// ListSubtreeAgentsAdminOnly 取整棵子树。仅平台/管理员可调，代理侧禁止使用。
func ListSubtreeAgentsAdminOnly(agent *Agent) ([]*Agent, error) {
	if agent == nil {
		return nil, errors.New("代理为空")
	}
	var agents []*Agent
	err := subtreeScopeQuery(DB, agent).Order("id ASC").Find(&agents).Error
	return agents, err
}

// CreateAgentWithTx 落库一个新代理/商户，自动维护 RootAgentId。
func CreateAgentWithTx(tx *gorm.DB, agent *Agent) error {
	if agent == nil {
		return errors.New("代理为空")
	}
	if agent.OwnerUserId <= 0 {
		return errors.New("代理拥有者为空")
	}
	if !IsValidAgentType(agent.Type) {
		return errors.New("代理类型不合法")
	}
	if tx == nil {
		tx = DB
	}
	if err := tx.Create(agent).Error; err != nil {
		return err
	}
	if agent.ParentAgentId == 0 && agent.RootAgentId == 0 {
		agent.RootAgentId = agent.Id
		if err := tx.Model(&Agent{}).Where("id = ?", agent.Id).Update("root_agent_id", agent.Id).Error; err != nil {
			return err
		}
	}
	return nil
}

// AgentOwnerTaken 判断某用户是否已经是某个代理/商户的拥有者。
func AgentOwnerTaken(tx *gorm.DB, userId int) (bool, error) {
	if tx == nil {
		tx = DB
	}
	var count int64
	err := tx.Model(&Agent{}).Where("owner_user_id = ?", userId).Count(&count).Error
	return count > 0, err
}

// LockAgentForUpdate 加锁读取代理，用于余额校验等需要串行化的场景。
func LockAgentForUpdate(tx *gorm.DB, agentId int) (*Agent, error) {
	if tx == nil {
		tx = DB
	}
	var agent Agent
	if err := lockForUpdate(tx).First(&agent, "id = ?", agentId).Error; err != nil {
		return nil, err
	}
	return &agent, nil
}

// AddAgentEarningQuota 调整代理的可提现分润余额，delta 可为负。
func AddAgentEarningQuota(tx *gorm.DB, agentId int, delta int) error {
	if tx == nil {
		tx = DB
	}
	return tx.Model(&Agent{}).Where("id = ?", agentId).
		Update("earning_quota", gorm.Expr("earning_quota + ?", delta)).Error
}

// AddAgentWithdrawnQuota 累加代理的已提现总额。
func AddAgentWithdrawnQuota(tx *gorm.DB, agentId int, delta int) error {
	if tx == nil {
		tx = DB
	}
	return tx.Model(&Agent{}).Where("id = ?", agentId).
		Update("withdrawn_quota", gorm.Expr("withdrawn_quota + ?", delta)).Error
}

// SetAgentSubtreeStatus 批量设置某代理及其整棵子树的状态，返回受影响行数。
func SetAgentSubtreeStatus(tx *gorm.DB, agent *Agent, status int) (int, error) {
	if agent == nil {
		return 0, errors.New("代理为空")
	}
	if tx == nil {
		tx = DB
	}
	res := subtreeScopeQuery(tx.Model(&Agent{}), agent).
		Updates(map[string]interface{}{
			"status":          status,
			"pricing_version": gorm.Expr("pricing_version + ?", 1),
		})
	return int(res.RowsAffected), res.Error
}

// ReparentAgentSubtree 把一个代理连同其整棵无限深度子树挂到新的父节点下，并同步其拥有者的归属代理字段。
// newParent 为 nil 表示挂到平台直属。返回需要在事务提交后刷新用户鉴权缓存的 userId。
func ReparentAgentSubtree(tx *gorm.DB, agent *Agent, newParent *Agent) (int, error) {
	if agent == nil {
		return 0, errors.New("代理为空")
	}
	if tx == nil {
		tx = DB
	}
	if err := ValidateAgentPlacement(agent.Id, newParent); err != nil {
		return 0, err
	}

	oldPrefix := BuildAgentPath(agent)
	newPath := BuildAgentPath(newParent)
	newPrefix := newPath + strconv.Itoa(agent.Id) + "/"
	newParentId, newLevel, newRootId := 0, 0, agent.Id
	if newParent != nil {
		newParentId = newParent.Id
		newLevel = newParent.Level + 1
		if newParent.RootAgentId > 0 {
			newRootId = newParent.RootAgentId
		} else {
			newRootId = newParent.Id
		}
	}
	levelDelta := newLevel - agent.Level

	var descendants []*Agent
	descQuery := tx.Where("agent_path LIKE ?", oldPrefix+"%")
	if agent.RootAgentId > 0 {
		descQuery = tx.Where("root_agent_id = ? AND agent_path LIKE ?", agent.RootAgentId, oldPrefix+"%")
	}
	if err := descQuery.Find(&descendants).Error; err != nil {
		return 0, err
	}
	for _, node := range descendants {
		if err := tx.Model(&Agent{}).Where("id = ?", node.Id).Updates(map[string]interface{}{
			"root_agent_id":   newRootId,
			"agent_path":      newPrefix + strings.TrimPrefix(node.AgentPath, oldPrefix),
			"level":           node.Level + levelDelta,
			"pricing_version": gorm.Expr("pricing_version + ?", 1),
		}).Error; err != nil {
			return 0, err
		}
	}

	if err := tx.Model(&Agent{}).Where("id = ?", agent.Id).Updates(map[string]interface{}{
		"parent_agent_id": newParentId,
		"root_agent_id":   newRootId,
		"agent_path":      newPath,
		"level":           newLevel,
		"pricing_version": gorm.Expr("pricing_version + ?", 1),
	}).Error; err != nil {
		return 0, err
	}

	// 同步该下级代理拥有者的 users.parent_agent_id 并递增 auth_version，保证自用计费与登录域一致性。
	if err := tx.Model(&User{}).Where("id = ?", agent.OwnerUserId).Updates(map[string]interface{}{
		"parent_agent_id": newParentId,
		"auth_version":    gorm.Expr("auth_version + ?", 1),
	}).Error; err != nil {
		return 0, err
	}
	return agent.OwnerUserId, nil
}

// BumpSubtreePricingVersion 在改价后使整棵子树的定价版本递增。
func BumpSubtreePricingVersion(tx *gorm.DB, agent *Agent) error {
	if agent == nil {
		return errors.New("代理为空")
	}
	if tx == nil {
		tx = DB
	}
	return subtreeScopeQuery(tx.Model(&Agent{}), agent).
		Update("pricing_version", gorm.Expr("pricing_version + ?", 1)).Error
}

// CountAgentSubUsersByAgentIds 批量统计各商户/代理名下的直接用户数。
func CountAgentSubUsersByAgentIds(agentIds []int) (map[int]int64, error) {
	result := make(map[int]int64, len(agentIds))
	if len(agentIds) == 0 {
		return result, nil
	}
	var rows []struct {
		ParentAgentId int
		Cnt           int64
	}
	err := DB.Model(&User{}).
		Select("parent_agent_id, COUNT(*) AS cnt").
		Where("parent_agent_id IN ?", agentIds).
		Group("parent_agent_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		result[r.ParentAgentId] = r.Cnt
	}
	return result, nil
}

// ListAgentSubUsersPaged 商户分页查询名下直接归属的子用户（支持用户名/邮箱/显示名搜索）。
func ListAgentSubUsersPaged(agentId int, keyword string, offset, limit int) ([]*User, int64, error) {
	if agentId <= 0 {
		return nil, 0, errors.New("代理 id 为空")
	}
	return listScopedUsersPaged(DB.Model(&User{}).Where("parent_agent_id = ?", agentId), keyword, offset, limit)
}

// ListAgentInvitedUsersPaged 推广代理分页查询同站点下由自己直接邀请注册的用户（支持用户名/邮箱/显示名搜索）。
func ListAgentInvitedUsersPaged(parentAgentId, inviterUserId int, keyword string, offset, limit int) ([]*User, int64, error) {
	if inviterUserId <= 0 {
		return nil, 0, errors.New("邀请人 id 为空")
	}
	return listScopedUsersPaged(
		DB.Model(&User{}).Where("parent_agent_id = ? AND inviter_id = ?", parentAgentId, inviterUserId),
		keyword, offset, limit,
	)
}

func listScopedUsersPaged(query *gorm.DB, keyword string, offset, limit int) ([]*User, int64, error) {
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(trimmed)
		pattern := "%" + escaped + "%"
		if id, err := strconv.Atoi(trimmed); err == nil && id > 0 {
			query = query.Where("(id = ? OR username LIKE ? ESCAPE '!' OR display_name LIKE ? ESCAPE '!' OR email LIKE ? ESCAPE '!')",
				id, pattern, pattern, pattern)
		} else {
			query = query.Where("(username LIKE ? ESCAPE '!' OR display_name LIKE ? ESCAPE '!' OR email LIKE ? ESCAPE '!')",
				pattern, pattern, pattern)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	users := make([]*User, 0)
	if err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&users).Error; err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

// TransferAgentSubUserQuota 商户与直接子用户之间原子划转余额（credit=给子用户充值，debit=从子用户扣回）。
// 按 user_id 升序加行锁以彻底消除双向并发死锁，事务提交后同步 Redis 额度缓存。
func TransferAgentSubUserQuota(agent *Agent, subUserId int, amount int, creditSubUser bool, ip, note string) (ownerAfter int, subUserAfter int, err error) {
	if agent == nil {
		return 0, 0, errors.New("商户为空")
	}
	return transferScopedUserQuota(agent, subUserId, amount, creditSubUser, func(sub *User) bool {
		return sub.ParentAgentId == agent.Id
	}, ip, note)
}

// CreditAffiliateInvitedUserQuota 推广代理使用自身可用余额向本人直接邀请的同站用户充值划转（仅支持充值，不支持扣回）。
func CreditAffiliateInvitedUserQuota(agent *Agent, enclosingResellerId, subUserId, amount int, ip, note string) (ownerAfter int, subUserAfter int, err error) {
	if agent == nil {
		return 0, 0, errors.New("代理为空")
	}
	return transferScopedUserQuota(agent, subUserId, amount, true, func(sub *User) bool {
		return sub.ParentAgentId == enclosingResellerId && sub.InviterId == agent.OwnerUserId
	}, ip, note)
}

func transferScopedUserQuota(agent *Agent, subUserId int, amount int, creditSubUser bool, isOwned func(*User) bool, ip, note string) (ownerAfter int, subUserAfter int, err error) {
	if amount <= 0 {
		return 0, 0, errors.New("划转额度必须大于 0")
	}
	if subUserId <= 0 || subUserId == agent.OwnerUserId {
		return 0, 0, ErrSubUserTransferSelf
	}

	firstId, secondId := agent.OwnerUserId, subUserId
	if firstId > secondId {
		firstId, secondId = secondId, firstId
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		var firstUser, secondUser User
		if err := lockForUpdate(tx).First(&firstUser, "id = ?", firstId).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).First(&secondUser, "id = ?", secondId).Error; err != nil {
			return err
		}

		var owner, sub *User
		if firstUser.Id == agent.OwnerUserId {
			owner = &firstUser
			sub = &secondUser
		} else {
			owner = &secondUser
			sub = &firstUser
		}

		if !isOwned(sub) {
			return ErrSubUserNotBelongToAgent
		}

		action := AgentAuditActionPayToUser
		oldVal := fmt.Sprintf("owner_quota=%d,sub_quota=%d", owner.Quota, sub.Quota)
		if creditSubUser {
			if owner.Quota < amount {
				return ErrInsufficientUserQuota
			}
			ownerAfter = owner.Quota - amount
			subUserAfter = sub.Quota + amount
		} else {
			action = AgentAuditActionRefundFromUser
			if sub.Quota < amount {
				return ErrInsufficientUserQuota
			}
			ownerAfter = owner.Quota + amount
			subUserAfter = sub.Quota - amount
		}

		if err := tx.Model(&User{}).Where("id = ?", owner.Id).Update("quota", ownerAfter).Error; err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", sub.Id).Update("quota", subUserAfter).Error; err != nil {
			return err
		}

		newVal := fmt.Sprintf("amount=%d,owner_quota=%d,sub_quota=%d", amount, ownerAfter, subUserAfter)
		return RecordAgentAudit(tx, &AgentAuditLog{
			AgentId:        agent.Id,
			OperatorUserId: agent.OwnerUserId,
			Action:         action,
			TargetType:     "sub_user",
			TargetId:       strconv.Itoa(sub.Id),
			OldValue:       oldVal,
			NewValue:       newVal,
			Ip:             ip,
			Note:           note,
		})
	})
	if err != nil {
		return 0, 0, err
	}

	if creditSubUser {
		_ = cacheDecrUserQuota(agent.OwnerUserId, int64(amount))
		syncCreditUserQuotaCache(subUserId, amount, "agent_pay_to_user")
	} else {
		_ = cacheDecrUserQuota(subUserId, int64(amount))
		syncCreditUserQuotaCache(agent.OwnerUserId, amount, "agent_refund_from_user")
	}
	common.SysLog(fmt.Sprintf("merchant agent=%d owner=%d sub_user=%d credit=%v amount=%d",
		agent.Id, agent.OwnerUserId, subUserId, creditSubUser, amount))
	return ownerAfter, subUserAfter, nil
}
