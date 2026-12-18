package service

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetAllAgentTestState(t *testing.T) {
	t.Helper()
	prevEnabled := operation_setting.GetAgentSetting().Enabled
	operation_setting.GetAgentSetting().Enabled = true
	tmpUploadDir := t.TempDir()
	t.Setenv("AGENT_UPLOAD_DIR", tmpUploadDir)

	clear := func() {
		model.DB.Exec("DELETE FROM agents")
		model.DB.Exec("DELETE FROM agent_domains")
		model.DB.Exec("DELETE FROM agent_group_costs")
		model.DB.Exec("DELETE FROM agent_group_sells")
		model.DB.Exec("DELETE FROM agent_earnings_outbox")
		model.DB.Exec("DELETE FROM agent_ledger")
		model.DB.Exec("DELETE FROM agent_withdraw_requests")
		model.DB.Exec("DELETE FROM agent_audit_logs")
		model.DB.Exec("DELETE FROM users")
		InvalidateAgentPricingCache()
	}
	clear()
	t.Cleanup(func() {
		operation_setting.GetAgentSetting().Enabled = prevEnabled
		clear()
	})
}

func seedSvcUser(t *testing.T, name string, parentAgentId int, inviterId int, quota int) *model.User {
	t.Helper()
	u := &model.User{
		Username:      name,
		Password:      "password123",
		DisplayName:   name,
		Email:         name + "@example.com",
		Role:          common.RoleCommonUser,
		Status:        common.UserStatusEnabled,
		Group:         "default",
		AffCode:       "c-" + name,
		ParentAgentId: parentAgentId,
		InviterId:     inviterId,
		Quota:         quota,
		AuthVersion:   1,
	}
	require.NoError(t, model.DB.Create(u).Error)
	return u
}

// 1. 验证 100 层经销商户（reseller）无限下级定价、差价切分与账本守恒（远超旧 40 层上限）。
func TestUnlimited100LevelResellerPricingAndSettlement(t *testing.T) {
	resetAllAgentTestState(t)

	const levels = 100
	agents := make([]*model.Agent, 0, levels)
	owners := make([]*model.User, 0, levels)

	rootUser := seedSvcUser(t, "r100-0", 0, 0, 0)
	rootAgent, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1,
		TargetUserId:   rootUser.Id,
		Type:           model.AgentTypeReseller,
		Name:           "M-L1",
	})
	require.NoError(t, err)
	require.NoError(t, SetPlatformAgentCostRate(1, rootAgent.Id, "default", 0.50))
	agents = append(agents, rootAgent)
	owners = append(owners, rootUser)

	// 逐级创建 L2..L100，每层加价 0.01（0.50 -> 1.49），L100 终端零售价设为 1.60
	for i := 1; i < levels; i++ {
		u := seedSvcUser(t, fmt.Sprintf("r100-%d", i), agents[i-1].Id, 0, 0)
		child, err := CreateSubAgent(CreateAgentInput{
			OperatorUserId: owners[i-1].Id,
			TargetUserId:   u.Id,
			Type:           model.AgentTypeReseller,
			Name:           fmt.Sprintf("M-L%d", i+1),
		})
		require.NoError(t, err)
		cost := 0.50 + float64(i)*0.01
		require.NoError(t, SetChildCostRate(owners[i-1].Id, child.Id, "default", cost))
		agents = append(agents, child)
		owners = append(owners, u)
	}

	leafIdx := levels - 1
	require.NoError(t, SetOwnSellRate(owners[leafIdx].Id, "default", 1.60))

	customer := seedSvcUser(t, "customer-l100", agents[leafIdx].Id, 0, 5_000_000)
	chain := ResolveAgentPricing(customer.Id, "default")
	require.True(t, chain.Applies)
	require.Len(t, chain.Ancestors, levels)
	assert.InDelta(t, 1.60, chain.PaidRate, 1e-9)

	sumRates := chain.PlatformRate()
	for _, m := range chain.LevelMargins() {
		assert.Greater(t, m.CostRate, 0.0)
		sumRates += m.CostRate
	}
	assert.InDelta(t, chain.PaidRate, sumRates, 1e-9, "100 层平台成本 + 各级差价之和必须恒等于终端实付倍率")

	// 终端客户消费 1,600,000 quota（对应 base = 1,000,000）：
	// L1..L99 每级差价 0.01 => 10,000 quota；L100 差价 0.11 => 110,000 quota；平台隐式留存 500,000 quota。
	info := &relaycommon.RelayInfo{UserId: customer.Id, UsingGroup: "default"}
	EnsureAgentPricing(info)
	RecordAgentConsumeEarnings(info, 1_600_000)

	// 100 行聚合分润一轮结算完毕
	creditedTotal, rows := SettleAgentEarningsOnce()
	assert.Equal(t, levels, rows)
	assert.InDelta(t, 1_100_000, creditedTotal, levels, "100 层总发出分润应等于 1.10 * base")
	assert.LessOrEqual(t, creditedTotal+500_000, 1_600_000, "严格守恒：绝不超发")

	l1Reload, err := model.GetAgentById(agents[0].Id)
	require.NoError(t, err)
	assert.InDelta(t, 10_000, l1Reload.EarningQuota, 2)

	l100Reload, err := model.GetAgentById(agents[leafIdx].Id)
	require.NoError(t, err)
	assert.InDelta(t, 110_000, l100Reload.EarningQuota, 2)
}

// 2. 验证 80 层树形推广代理（affiliate）无限级逐层抽佣与对账守恒（远超旧 40 层上限）。
func TestUnlimited80LevelHierarchicalAffiliateChain(t *testing.T) {
	resetAllAgentTestState(t)

	mOwner := seedSvcUser(t, "aff-merchant-owner", 0, 0, 0)
	merchant, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1,
		TargetUserId:   mOwner.Id,
		Type:           model.AgentTypeReseller,
		Name:           "RootMerchant",
	})
	require.NoError(t, err)
	require.NoError(t, SetPlatformAgentCostRate(1, merchant.Id, "default", 0.50))
	require.NoError(t, SetOwnSellRate(mOwner.Id, "default", 1.50))

	// 构建 80 层推广下级：Merchant -> E1 (80%) -> E2 (95%) -> ... -> E80 (95%)
	const affDepth = 80
	affAgents := make([]*model.Agent, 0, affDepth)
	affOwners := make([]*model.User, 0, affDepth)

	u0 := seedSvcUser(t, "e-0", merchant.Id, mOwner.Id, 0)
	e0, err := CreateSubAgent(CreateAgentInput{
		OperatorUserId: mOwner.Id,
		TargetUserId:   u0.Id,
		Type:           model.AgentTypeAffiliate,
		Name:           "Aff-1",
	})
	require.NoError(t, err)
	require.NoError(t, SetChildAffiliateRebateRate(mOwner.Id, e0.Id, 80))
	affAgents = append(affAgents, e0)
	affOwners = append(affOwners, u0)

	for i := 1; i < affDepth; i++ {
		ui := seedSvcUser(t, fmt.Sprintf("e-%d", i), merchant.Id, affOwners[i-1].Id, 0)
		ei, err := CreateSubAgent(CreateAgentInput{
			OperatorUserId: affOwners[i-1].Id,
			TargetUserId:   ui.Id,
			Type:           model.AgentTypeAffiliate,
			Name:           fmt.Sprintf("Aff-%d", i+1),
		})
		require.NoError(t, err)
		require.NoError(t, SetChildAffiliateRebateRate(affOwners[i-1].Id, ei.Id, 95))
		affAgents = append(affAgents, ei)
		affOwners = append(affOwners, ui)
	}

	// 终端消费者由第 80 层推广员邀请，在 merchant 站点注册并消费 1,500,000（商户总差价 = 1,000,000）
	buyer := seedSvcUser(t, "aff-buyer", merchant.Id, affOwners[affDepth-1].Id, 5_000_000)
	info := &relaycommon.RelayInfo{UserId: buyer.Id, UsingGroup: "default"}
	EnsureAgentPricing(info)
	RecordAgentConsumeEarnings(info, 1_500_000)
	creditedTotal, _ := SettleAgentEarningsOnce()

	mReload, err := model.GetAgentById(merchant.Id)
	require.NoError(t, err)
	assert.Equal(t, 200_000, mReload.EarningQuota, "商户固定保留 20% 差价，不受下级 80 层裂变影响")

	e80Reload, err := model.GetAgentById(affAgents[affDepth-1].Id)
	require.NoError(t, err)
	assert.Greater(t, e80Reload.EarningQuota, 0, "第 80 层推广员仍能正常分到返佣")
	assert.Equal(t, 1_000_000, creditedTotal, "商户净得 + 80 层推广员返佣之和恒等于原始差价 1,000,000")
}

// 3. 验证订阅套餐消费不计提现金分润。
func TestSubscriptionBillingDoesNotMintAgentEarnings(t *testing.T) {
	resetAllAgentTestState(t)

	mOwner := seedSvcUser(t, "sub-m-owner", 0, 0, 0)
	merchant, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: mOwner.Id, Type: model.AgentTypeReseller, Name: "SubGuard",
	})
	require.NoError(t, err)
	require.NoError(t, SetPlatformAgentCostRate(1, merchant.Id, "default", 0.5))
	require.NoError(t, SetOwnSellRate(mOwner.Id, "default", 1.0))

	buyer := seedSvcUser(t, "sub-buyer", merchant.Id, 0, 0)
	info := &relaycommon.RelayInfo{
		UserId:        buyer.Id,
		UsingGroup:    "default",
		BillingSource: BillingSourceSubscription,
	}
	EnsureAgentPricing(info)
	RecordAgentConsumeEarnings(info, 1_000_000)
	credited, rows := SettleAgentEarningsOnce()
	assert.Zero(t, credited)
	assert.Zero(t, rows)
}

// 4. 验证多级商户白标域名登录与会话隔离边界。
func TestMultiLevelDomainHostScopeIsolation(t *testing.T) {
	resetAllAgentTestState(t)

	mainUser := seedSvcUser(t, "main-u", 0, 0, 0)
	ownerA := seedSvcUser(t, "owner-a", 0, 0, 0)
	merchantA, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: ownerA.Id, Type: model.AgentTypeReseller, Name: "MA",
	})
	require.NoError(t, err)

	subUserA := seedSvcUser(t, "sub-a", merchantA.Id, 0, 0)
	ownerB := seedSvcUser(t, "owner-b", merchantA.Id, 0, 0)
	merchantB, err := CreateSubAgent(CreateAgentInput{
		OperatorUserId: ownerA.Id, TargetUserId: ownerB.Id, Type: model.AgentTypeReseller, Name: "MB",
	})
	require.NoError(t, err)
	subUserB := seedSvcUser(t, "sub-b", merchantB.Id, 0, 0)

	ownerC := seedSvcUser(t, "owner-c", 0, 0, 0)
	merchantC, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: ownerC.Id, Type: model.AgentTypeReseller, Name: "MC",
	})
	require.NoError(t, err)

	// 无独立域名模式下：商户名下用户与下级代理可直接在主站登录推广（无需强制每层买域名）
	assert.NoError(t, ValidateUserHostAgentScope(subUserA.Id, common.RoleCommonUser, subUserA.ParentAgentId, 0), "未绑白标域名时允许在主站登录")
	assert.NoError(t, ValidateUserHostAgentScope(ownerB.Id, common.RoleCommonUser, ownerB.ParentAgentId, 0), "未绑白标域名时下级商户允许在主站登录")

	// 一旦商户绑定并验证了自有白标域名，域名隔离立即生效
	require.NoError(t, model.DB.Create(&model.AgentDomain{AgentId: merchantA.Id, Domain: "a.shop.test", Verified: true}).Error)
	require.NoError(t, model.DB.Create(&model.AgentDomain{AgentId: merchantB.Id, Domain: "b.shop.test", Verified: true}).Error)
	require.NoError(t, model.DB.Create(&model.AgentDomain{AgentId: merchantC.Id, Domain: "c.shop.test", Verified: true}).Error)

	// 主站（hostAgentId = 0）
	assert.NoError(t, ValidateUserHostAgentScope(mainUser.Id, common.RoleCommonUser, mainUser.ParentAgentId, 0))
	assert.NoError(t, ValidateUserHostAgentScope(ownerA.Id, common.RoleCommonUser, ownerA.ParentAgentId, 0), "一级商户拥有者可登录主站")
	assert.ErrorIs(t, ValidateUserHostAgentScope(subUserA.Id, common.RoleCommonUser, subUserA.ParentAgentId, 0), ErrDomainScopeMismatch, "商户子用户禁止登录主站")
	assert.ErrorIs(t, ValidateUserHostAgentScope(ownerB.Id, common.RoleCommonUser, ownerB.ParentAgentId, 0), ErrDomainScopeMismatch, "二级商户禁止登录主站")

	// 一级商户域名 M_A
	assert.NoError(t, ValidateUserHostAgentScope(ownerA.Id, common.RoleCommonUser, ownerA.ParentAgentId, merchantA.Id), "M_A 拥有者可登录 M_A")
	assert.NoError(t, ValidateUserHostAgentScope(subUserA.Id, common.RoleCommonUser, subUserA.ParentAgentId, merchantA.Id), "M_A 子用户可登录 M_A")
	assert.NoError(t, ValidateUserHostAgentScope(ownerB.Id, common.RoleCommonUser, ownerB.ParentAgentId, merchantA.Id), "二级商户拥有者作为 M_A 下级可登录 M_A")
	assert.ErrorIs(t, ValidateUserHostAgentScope(mainUser.Id, common.RoleCommonUser, mainUser.ParentAgentId, merchantA.Id), ErrDomainScopeMismatch)
	assert.ErrorIs(t, ValidateUserHostAgentScope(subUserB.Id, common.RoleCommonUser, subUserB.ParentAgentId, merchantA.Id), ErrDomainScopeMismatch, "M_B 的终端子用户禁止跨级登录 M_A")
	assert.ErrorIs(t, ValidateUserHostAgentScope(99999, common.RoleAdminUser, 0, merchantA.Id), ErrDomainScopeMismatch, "平台管理员不在第三方白标域使用会话")

	// 二级商户域名 M_B
	assert.NoError(t, ValidateUserHostAgentScope(ownerB.Id, common.RoleCommonUser, ownerB.ParentAgentId, merchantB.Id), "M_B 拥有者可登录自己的域名 M_B")
	assert.NoError(t, ValidateUserHostAgentScope(subUserB.Id, common.RoleCommonUser, subUserB.ParentAgentId, merchantB.Id), "M_B 子用户可登录 M_B")
	assert.ErrorIs(t, ValidateUserHostAgentScope(ownerA.Id, common.RoleCommonUser, ownerA.ParentAgentId, merchantB.Id), ErrDomainScopeMismatch, "上级商户不可侵入下级独立白标站")
	assert.ErrorIs(t, ValidateUserHostAgentScope(ownerC.Id, common.RoleCommonUser, ownerC.ParentAgentId, merchantB.Id), ErrDomainScopeMismatch)
	assert.ErrorIs(t, ValidateUserHostAgentScope(subUserA.Id, common.RoleCommonUser, subUserA.ParentAgentId, merchantC.Id), ErrDomainScopeMismatch, "不同分支商户的域名严格隔离")

	// 冻结上级 M_A 后，M_A 与下级 M_B 站点访问与 API 链路校验一并阻断
	_, err = FreezeAgentSubtree(1, merchantA.Id, "risk")
	require.NoError(t, err)
	assert.ErrorIs(t, ValidateUserHostAgentScope(subUserB.Id, common.RoleCommonUser, subUserB.ParentAgentId, merchantB.Id), ErrMerchantSiteSuspended)
	assert.ErrorIs(t, ValidateAgentChainActiveForUser(subUserB.ParentAgentId), ErrMerchantSiteSuspended)
}

// 5. 验证商户 Logo 上传防 SVG XSS、路径防穿越，以及专属公告与外链净化及白标读取。
func TestMerchantLogoUploadSecurityAndBrandingNoticeLinks(t *testing.T) {
	resetAllAgentTestState(t)

	owner := seedSvcUser(t, "brand-m", 0, 0, 800_000)
	merchant, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: owner.Id, Type: model.AgentTypeReseller, Name: "BrandM",
	})
	require.NoError(t, err)

	// 伪装成图片的 SVG 必须被魔数嗅探拦截
	svgPayload := `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`
	_, err = SaveAgentLogoUpload(owner.Id, strings.NewReader(svgPayload), "127.0.0.1")
	assert.ErrorIs(t, err, ErrAgentLogoType)

	// 合法 2x2 PNG 上传成功且可通过安全路径解析
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	var pngBuf bytes.Buffer
	require.NoError(t, png.Encode(&pngBuf, img))

	logoURL, err := SaveAgentLogoUpload(owner.Id, &pngBuf, "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(logoURL, fmt.Sprintf("/agent-assets/%d/logo-", merchant.Id)))

	parts := strings.Split(strings.TrimPrefix(logoURL, "/agent-assets/"), "/")
	require.Len(t, parts, 2)
	diskPath, ok := ResolveSafeAgentAssetPath(parts[0], parts[1])
	assert.True(t, ok)
	assert.NotEmpty(t, diskPath)

	// 路径穿越攻击被拒绝
	_, ok = ResolveSafeAgentAssetPath(parts[0], "../etc/passwd")
	assert.False(t, ok)

	// 默认 CNAME 解析目标为 models.one，且支持管理员自定义域名/IP 并自动规整，禁止商户抢绑平台解析域名
	prevTarget := operation_setting.GetAgentSetting().ServerTarget
	t.Cleanup(func() { operation_setting.GetAgentSetting().ServerTarget = prevTarget })
	operation_setting.GetAgentSetting().ServerTarget = ""
	dnsDefault := GetAgentDnsServerInfo()
	assert.Equal(t, "models.one", dnsDefault.ServerTarget)
	assert.Equal(t, "CNAME", dnsDefault.RecommendedRecord)
	_, err = BindAgentDomain(owner.Id, "https://Models.One/")
	assert.ErrorIs(t, err, ErrAgentDomainReserved)

	operation_setting.GetAgentSetting().ServerTarget = "https://CNAME.Models.One:443/"
	dnsCustom := GetAgentDnsServerInfo()
	assert.Equal(t, "cname.models.one", dnsCustom.ServerTarget)
	assert.Equal(t, "CNAME", dnsCustom.RecommendedRecord)
	_, err = BindAgentDomain(owner.Id, "cname.models.one")
	assert.ErrorIs(t, err, ErrAgentDomainReserved)

	// 域名绑定 + DNS 验证（同时测试子域名与顶级域名/根域名 + URL 粘贴规整）
	domRow, err := BindAgentDomain(owner.Id, "Ai.MyShop.com")
	require.NoError(t, err)
	apexRow, err := BindAgentDomain(owner.Id, "https://MyApexShop.com/")
	require.NoError(t, err)
	assert.Equal(t, "myapexshop.com", apexRow.Domain)

	// 带路径的 URL 仍被拒绝
	_, err = BindAgentDomain(owner.Id, "https://myapexshop.com/v1")
	assert.Error(t, err)

	prevLookup := lookupAgentDomainTXT
	lookupAgentDomainTXT = func(host string) ([]string, error) {
		switch host {
		case "_domain-verify.ai.myshop.com":
			return []string{domRow.VerifyToken}, nil
		case "myapexshop.com":
			return []string{`"` + apexRow.VerifyToken + `"`}, nil
		}
		return nil, fmt.Errorf("no txt")
	}
	t.Cleanup(func() { lookupAgentDomainTXT = prevLookup })

	require.NoError(t, VerifyAgentDomain(owner.Id, domRow.Id))
	require.NoError(t, VerifyAgentDomain(owner.Id, apexRow.Id))

	// 危险协议外链被拦截
	err = UpdateAgentDomainBranding(owner.Id, domRow.Id, &model.AgentDomain{
		DocsLink: "javascript:alert(1)",
	})
	assert.Error(t, err)

	// 正常品牌 + 专属公告 + 外链 + XSS 自动剥离
	require.NoError(t, UpdateAgentDomainBranding(owner.Id, domRow.Id, &model.AgentDomain{
		SiteName:      "星云API",
		SiteLogo:      logoURL,
		BrandColor:    "#2563eb",
		CustomCss:     "</style><script>alert(1)</script> .hero { color: red; }",
		Notice:        "欢迎来到星云站<script>evil()</script>",
		Announcements: `[{"title":"维护通知","content":"今晚升级<iframe src=x></iframe>","publishDate":"2026-12-02","type":"important"}]`,
		DocsLink:      "https://docs.myshop.com",
		PurchaseUrl:   "https://pay.myshop.com/buy",
		SeoTitle:      "星云API开放平台",
	}))

	branding, ok := GetAgentSiteBranding(merchant.Id, "ai.myshop.com:443")
	require.True(t, ok)
	assert.Equal(t, "星云API", branding.SiteName)
	assert.Equal(t, logoURL, branding.SiteLogo)
	assert.Equal(t, "https://docs.myshop.com", branding.DocsLink)
	assert.Equal(t, "https://pay.myshop.com/buy", branding.PurchaseUrl)
	assert.NotContains(t, branding.Notice, "<script")
	assert.NotContains(t, branding.CustomCss, "</style")
	require.Len(t, branding.Announcements, 1)
	assert.Equal(t, "维护通知", branding.Announcements[0].Title)
	assert.NotContains(t, branding.Announcements[0].Content, "<iframe")

	// 子用户查询与划转服务层验证
	sub := seedSvcUser(t, "shop-customer-1", merchant.Id, 0, 50_000)
	list, total, err := ListMerchantSubUsers(owner.Id, "shop-customer", 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, list, 1)
	assert.Equal(t, sub.Id, list[0].Id)

	ownerAfter, subAfter, err := TransferMerchantSubUserQuota(owner.Id, sub.Id, 200_000, "credit", "127.0.0.1", "vip")
	require.NoError(t, err)
	assert.Equal(t, 600_000, ownerAfter)
	assert.Equal(t, 250_000, subAfter)

	// 推广代理直邀用户查询与「仅允许充值划转」权限边界验证
	affOwner := seedSvcUser(t, "shop-aff-owner", merchant.Id, owner.Id, 500_000)
	_, err = CreateSubAgent(CreateAgentInput{
		OperatorUserId: owner.Id, TargetUserId: affOwner.Id, Type: model.AgentTypeAffiliate, Name: "ShopAff",
	})
	require.NoError(t, err)

	invitedByAff := seedSvcUser(t, "aff-invited-tester", merchant.Id, affOwner.Id, 10_000)
	otherShopUser := seedSvcUser(t, "other-shop-customer", merchant.Id, owner.Id, 20_000)

	affList, affTotal, err := ListMerchantSubUsers(affOwner.Id, "", 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), affTotal)
	require.Len(t, affList, 1)
	assert.Equal(t, invitedByAff.Id, affList[0].Id, "推广代理仅能看到本人直接邀请的同站用户")

	affAfter, inviteeAfter, err := TransferMerchantSubUserQuota(affOwner.Id, invitedByAff.Id, 100_000, "credit", "127.0.0.1", "test credit")
	require.NoError(t, err)
	assert.Equal(t, 400_000, affAfter)
	assert.Equal(t, 110_000, inviteeAfter)

	// 推广代理严禁扣回额度
	_, _, err = TransferMerchantSubUserQuota(affOwner.Id, invitedByAff.Id, 10_000, "debit", "127.0.0.1", "no debit")
	assert.ErrorIs(t, err, ErrAffiliateDebitNotAllowed)

	// 推广代理严禁越权给非本人邀请的商户客户划转
	_, _, err = TransferMerchantSubUserQuota(affOwner.Id, otherShopUser.Id, 10_000, "credit", "127.0.0.1", "cross user")
	assert.ErrorIs(t, err, model.ErrSubUserNotBelongToAgent)
}

// 6. 验证「折上折」定价（平台分组基准倍率 × 代理折扣倍率）、多级差价守恒、平台改价实时联动与免费分组 0 倍率边界。
func TestStackedDiscountPricingEarningsAndLiveGroupRatioUpdate(t *testing.T) {
	resetAllAgentTestState(t)

	prevVip, hadVip := ratio_setting.GetGroupRatioSetting().GroupRatio.Get("vip")
	if !hadVip {
		prevVip = 1.0
	}
	ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", 0.5)
	t.Cleanup(func() {
		ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", prevVip)
	})

	owner1 := seedSvcUser(t, "stack-l1", 0, 0, 0)
	a1, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: owner1.Id, Type: model.AgentTypeReseller, Name: "StackL1",
	})
	require.NoError(t, err)
	// 平台 vip 分组倍率 0.5，给 L1 设 8 折（0.8） => 折后进货倍率 0.40
	require.NoError(t, SetPlatformAgentCostRate(1, a1.Id, "vip", 0.8))

	owner2 := seedSvcUser(t, "stack-l2", a1.Id, 0, 0)
	a2, err := CreateSubAgent(CreateAgentInput{
		OperatorUserId: owner1.Id, TargetUserId: owner2.Id, Type: model.AgentTypeReseller, Name: "StackL2",
	})
	require.NoError(t, err)
	// L1 给 L2 设 9 折（0.9） => 折后进货倍率 0.45；L2 终端售价设 1.2 => 折后零售倍率 0.60
	require.NoError(t, SetChildCostRate(owner1.Id, a2.Id, "vip", 0.9))
	require.NoError(t, SetOwnSellRate(owner2.Id, "vip", 1.2))

	customer := seedSvcUser(t, "stack-customer", a2.Id, 0, 2_000_000)

	// L1 自用：0.5 × 0.8 = 0.40
	self1 := ResolveAgentPricing(owner1.Id, "vip")
	require.True(t, self1.Applies)
	assert.True(t, self1.SelfUse)
	assert.InDelta(t, 0.5, self1.BaseGroupRatio, 1e-9)
	assert.InDelta(t, 0.40, self1.PaidRate, 1e-9)

	// L2 自用：0.5 × 0.9 = 0.45（L1 赚 0.05，L2 赚 0）
	self2 := ResolveAgentPricing(owner2.Id, "vip")
	require.True(t, self2.Applies)
	assert.True(t, self2.SelfUse)
	assert.InDelta(t, 0.45, self2.PaidRate, 1e-9)
	marginsSelf2 := self2.LevelMargins()
	require.Len(t, marginsSelf2, 2)
	assert.InDelta(t, 0.05, marginsSelf2[0].CostRate, 1e-9)
	assert.InDelta(t, 0.0, marginsSelf2[1].CostRate, 1e-9)

	// 终端客户与白标域名访客：0.5 × 1.2 = 0.60
	chain := ResolveAgentPricing(customer.Id, "vip")
	require.True(t, chain.Applies)
	assert.InDelta(t, 0.5, chain.BaseGroupRatio, 1e-9)
	assert.InDelta(t, 0.60, chain.PaidRate, 1e-9)
	assert.InDelta(t, 0.40, chain.PlatformRate(), 1e-9)

	domRatio, ok := AgentDomainGroupRatio(a2.Id, "vip")
	require.True(t, ok)
	assert.InDelta(t, 0.60, domRatio, 1e-9)

	// 终端消费 600,000 quota（对应模型基准 base = 1,000,000）：
	// 平台留存 400,000（0.40），L1 分润 50,000（0.05），L2 分润 150,000（0.15）
	info := &relaycommon.RelayInfo{UserId: customer.Id, UsingGroup: "vip"}
	EnsureAgentPricing(info)
	RecordAgentConsumeEarnings(info, 600_000)
	creditedTotal, rows := SettleAgentEarningsOnce()
	assert.Equal(t, 2, rows)
	assert.InDelta(t, 200_000, creditedTotal, 2)
	assert.LessOrEqual(t, creditedTotal+400_000, 600_000, "严格守恒：绝不超发")

	a1Reload, err := model.GetAgentById(a1.Id)
	require.NoError(t, err)
	assert.InDelta(t, 50_000, a1Reload.EarningQuota, 2)

	a2Reload, err := model.GetAgentById(a2.Id)
	require.NoError(t, err)
	assert.InDelta(t, 150_000, a2Reload.EarningQuota, 2)

	// 管理员在后台将 vip 平台分组倍率从 0.5 下调至 0.25（无需等待代理缓存过期即刻生效）
	ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", 0.25)
	chainAfter := ResolveAgentPricing(customer.Id, "vip")
	assert.InDelta(t, 0.25, chainAfter.BaseGroupRatio, 1e-9)
	assert.InDelta(t, 0.30, chainAfter.PaidRate, 1e-9)
	assert.InDelta(t, 0.20, chainAfter.PlatformRate(), 1e-9)
	domAfter, ok := AgentDomainGroupRatio(a2.Id, "vip")
	require.True(t, ok)
	assert.InDelta(t, 0.30, domAfter, 1e-9)

	// 免费分组（GroupRatio = 0）折上折仍为 0，且分润安全跳过不除零
	ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", 0)
	freeChain := ResolveAgentPricing(customer.Id, "vip")
	assert.True(t, freeChain.Applies)
	assert.Zero(t, freeChain.PaidRate)
	freeInfo := &relaycommon.RelayInfo{UserId: customer.Id, UsingGroup: "vip", AgentPricing: &freeChain}
	RecordAgentConsumeEarnings(freeInfo, 100_000)
	extraCredited, extraRows := SettleAgentEarningsOnce()
	assert.Zero(t, extraCredited)
	assert.Zero(t, extraRows)
}

// 7. 验证单用户专属倍率折扣（全局 + 按分组覆盖）：平台直客折上折、商户子用户折上折防倒挂及多级分润守恒。
func TestPerUserCustomRatioGlobalAndGroupOverrides(t *testing.T) {
	resetAllAgentTestState(t)

	prevVip, hadVip := ratio_setting.GetGroupRatioSetting().GroupRatio.Get("vip")
	if !hadVip {
		prevVip = 1.0
	}
	ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", 0.5)
	t.Cleanup(func() {
		ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", prevVip)
	})

	// 1) 平台直客：全局 0.8 + vip 分组覆盖 0.6
	directUser := seedSvcUser(t, "direct-vip-u", 0, 0, 1_000_000)
	require.NoError(t, model.UpdateUserCustomPricing(directUser.Id, 0.8, `{"vip":0.6}`))
	assert.InDelta(t, 0.80, GetUserGroupRatioForUser(directUser.Id, 0, "default", "default"), 1e-9)
	assert.InDelta(t, 0.30, GetUserGroupRatioForUser(directUser.Id, 0, "default", "vip"), 1e-9)

	// 2) 商户子用户：L1 进货 0.8、零售 1.0
	mOwner := seedSvcUser(t, "m-ratio-owner", 0, 0, 0)
	m, err := CreatePlatformAgent(CreateAgentInput{
		OperatorUserId: 1, TargetUserId: mOwner.Id, Type: model.AgentTypeReseller, Name: "RatioMerchant",
	})
	require.NoError(t, err)
	require.NoError(t, SetPlatformAgentCostRate(1, m.Id, "vip", 0.8))
	require.NoError(t, SetOwnSellRate(mOwner.Id, "vip", 1.0))

	sub := seedSvcUser(t, "m-ratio-sub", m.Id, 0, 1_000_000)

	// 折后低于商户进货价（1.0 × 0.7 = 0.7 < 0.8）必须被拦
	err = UpdateMerchantSubUserCustomRatio(mOwner.Id, sub.Id, 0.7, "", "127.0.0.1")
	assert.Error(t, err)

	// 合法设置：全局 0.9，vip 单独 0.85（折后 0.5 × 0.85 = 0.425；平台 0.40，商户赚 0.025）
	require.NoError(t, UpdateMerchantSubUserCustomRatio(mOwner.Id, sub.Id, 0.9, `{"vip":0.85}`, "127.0.0.1"))
	chain := ResolveAgentPricing(sub.Id, "vip")
	require.True(t, chain.Applies)
	assert.InDelta(t, 0.425, chain.PaidRate, 1e-9)
	assert.InDelta(t, 0.40, chain.PlatformRate(), 1e-9)
	margins := chain.LevelMargins()
	require.Len(t, margins, 1)
	assert.InDelta(t, 0.025, margins[0].CostRate, 1e-9)
}
