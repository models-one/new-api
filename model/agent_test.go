package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cleanupAgentTables(t *testing.T) {
	t.Helper()
	clear := func() {
		DB.Exec("DELETE FROM agents")
		DB.Exec("DELETE FROM agent_domains")
		DB.Exec("DELETE FROM agent_group_costs")
		DB.Exec("DELETE FROM agent_group_sells")
		DB.Exec("DELETE FROM agent_earnings_outbox")
		DB.Exec("DELETE FROM agent_ledger")
		DB.Exec("DELETE FROM agent_withdraw_requests")
		DB.Exec("DELETE FROM agent_audit_logs")
		DB.Exec("DELETE FROM users")
	}
	clear()
	t.Cleanup(clear)
}

func seedModelTestUser(t *testing.T, username string, parentAgentId int, quota int) *User {
	t.Helper()
	u := &User{
		Username:      username,
		Password:      "password123",
		DisplayName:   username,
		Role:          common.RoleCommonUser,
		Status:        common.UserStatusEnabled,
		Group:         "default",
		AffCode:       "af-" + username,
		ParentAgentId: parentAgentId,
		Quota:         quota,
		AuthVersion:   1,
	}
	require.NoError(t, DB.Create(u).Error)
	return u
}

func TestAgentPathEncodingAndCycleGuard(t *testing.T) {
	root := &Agent{Id: 7, AgentPath: "/"}
	mid := &Agent{Id: 23, AgentPath: BuildAgentPath(root)}

	assert.Equal(t, "/", BuildAgentPath(nil))
	assert.Equal(t, "/7/", mid.AgentPath)
	assert.Equal(t, "/7/23/", BuildAgentPath(mid))

	assert.Nil(t, ParseAgentPath("/"))
	assert.Equal(t, []int{7}, ParseAgentPath("/7/"))
	assert.Equal(t, []int{7, 23}, ParseAgentPath("/7/23/"))

	assert.True(t, AgentPathContains("/7/23/", 7))
	assert.True(t, AgentPathContains("/7/23/", 23))
	assert.False(t, AgentPathContains("/17/", 7))
	assert.False(t, AgentPathContains("/71/", 7))
	assert.False(t, AgentPathContains("/7/23/", 2))

	require.NoError(t, ValidateAgentPlacement(0, mid))
	assert.ErrorIs(t, ValidateAgentPlacement(7, mid), ErrAgentPathCycle)
	assert.ErrorIs(t, ValidateAgentPlacement(23, mid), ErrAgentPathCycle)
}

// 验证彻底解除 40 层限制后，120 层无限下级树的创建、路径解析、子树冻结与上提接管全部准确。
func TestUnlimitedAgentHierarchyOver120Levels(t *testing.T) {
	cleanupAgentTables(t)

	const depth = 120
	nodes := make([]*Agent, 0, depth)
	var parent *Agent
	for i := 0; i < depth; i++ {
		parentId := 0
		if parent != nil {
			parentId = parent.Id
		}
		owner := seedModelTestUser(t, fmt.Sprintf("u120-%d", i), parentId, 0)
		require.NoError(t, ValidateAgentPlacement(0, parent))
		node := &Agent{
			OwnerUserId:    owner.Id,
			ParentAgentId:  parentId,
			AgentPath:      BuildAgentPath(parent),
			Level:          i,
			Type:           AgentTypeReseller,
			Name:           fmt.Sprintf("L%d", i+1),
			Status:         AgentStatusActive,
			PricingVersion: 1,
		}
		if parent != nil {
			node.RootAgentId = parent.RootAgentId
		}
		require.NoError(t, CreateAgentWithTx(nil, node))
		nodes = append(nodes, node)
		parent = node
	}

	leaf := nodes[depth-1]
	ancestors := ParseAgentPath(leaf.AgentPath)
	require.Len(t, ancestors, depth-1, "120 层叶节点必须完整保存 119 个祖先 ID，无任何截断")
	assert.Equal(t, nodes[0].Id, leaf.RootAgentId)
	assert.Equal(t, nodes[0].Id, ancestors[0])
	assert.Equal(t, nodes[depth-2].Id, ancestors[len(ancestors)-1])

	// 批量查询分批正常返回全部 120 个节点
	allIds := append(ancestors, leaf.Id)
	loadedMap, err := GetAgentsByIds(allIds)
	require.NoError(t, err)
	assert.Len(t, loadedMap, depth)

	// 冻结第 50 层（索引 49），应精确冻结 L50..L120 共 71 个节点，L1..L49 保持 Active
	affected, err := SetAgentSubtreeStatus(nil, nodes[49], AgentStatusFrozen)
	require.NoError(t, err)
	assert.Equal(t, depth-49, affected)

	l49, err := GetAgentById(nodes[48].Id)
	require.NoError(t, err)
	assert.Equal(t, AgentStatusActive, l49.Status)

	l120, err := GetAgentById(leaf.Id)
	require.NoError(t, err)
	assert.Equal(t, AgentStatusFrozen, l120.Status)

	// 将 L51（索引 50）连同其 70 层后代整体上提接管到 L49（索引 48）名下，并同步 owner 的 parent_agent_id
	ownerUid, err := ReparentAgentSubtree(nil, nodes[50], nodes[48])
	require.NoError(t, err)
	assert.Equal(t, nodes[50].OwnerUserId, ownerUid)

	reparentedLeaf, err := GetAgentById(leaf.Id)
	require.NoError(t, err)
	assert.Equal(t, depth-2, reparentedLeaf.Level)
	assert.False(t, AgentPathContains(reparentedLeaf.AgentPath, nodes[49].Id), "被绕过的冻结层不应再出现在路径中")
	assert.True(t, AgentPathContains(reparentedLeaf.AgentPath, nodes[48].Id))

	var l51Owner User
	require.NoError(t, DB.First(&l51Owner, "id = ?", nodes[50].OwnerUserId).Error)
	assert.Equal(t, nodes[48].Id, l51Owner.ParentAgentId, "上提接管必须同步下级拥有者的 users.parent_agent_id")
}

func TestTransferAgentSubUserQuotaAndEarningConversion(t *testing.T) {
	cleanupAgentTables(t)

	owner := seedModelTestUser(t, "m-owner", 0, 1_000_000)
	merchant := &Agent{
		OwnerUserId:  owner.Id,
		AgentPath:    "/",
		Type:         AgentTypeReseller,
		Name:         "MerchantA",
		Status:       AgentStatusActive,
		EarningQuota: 600_000,
	}
	require.NoError(t, CreateAgentWithTx(nil, merchant))

	subUser := seedModelTestUser(t, "m-sub", merchant.Id, 100_000)
	stranger := seedModelTestUser(t, "stranger", 0, 50_000)

	// 1. 给子用户充值划转 400,000
	ownerAfter, subAfter, err := TransferAgentSubUserQuota(merchant, subUser.Id, 400_000, true, "127.0.0.1", "topup")
	require.NoError(t, err)
	assert.Equal(t, 600_000, ownerAfter)
	assert.Equal(t, 500_000, subAfter)

	// 2. 从子用户扣回 150,000
	ownerAfter, subAfter, err = TransferAgentSubUserQuota(merchant, subUser.Id, 150_000, false, "127.0.0.1", "refund")
	require.NoError(t, err)
	assert.Equal(t, 750_000, ownerAfter)
	assert.Equal(t, 350_000, subAfter)

	// 3. 余额不足与非本商户子用户均被拒绝
	_, _, err = TransferAgentSubUserQuota(merchant, subUser.Id, 9_000_000, true, "127.0.0.1", "")
	assert.ErrorIs(t, err, ErrInsufficientUserQuota)

	_, _, err = TransferAgentSubUserQuota(merchant, stranger.Id, 10_000, true, "127.0.0.1", "")
	assert.ErrorIs(t, err, ErrSubUserNotBelongToAgent)

	_, _, err = TransferAgentSubUserQuota(merchant, owner.Id, 10_000, true, "127.0.0.1", "")
	assert.ErrorIs(t, err, ErrSubUserTransferSelf)

	// 4. 分润钱包转入自身可用余额 250,000
	earnAfter, quotaAfter, err := TransferAgentEarningToUserQuota(merchant.Id, 250_000, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, 350_000, earnAfter)
	assert.Equal(t, 1_000_000, quotaAfter)
}
