package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMerchantWhiteLabelStatusNoticeTopUpAndLoginIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	prevDB := model.DB
	prevRedis := common.RedisEnabled
	prevGitHub := common.GitHubOAuthEnabled
	prevTopUpLink := common.TopUpLink
	prevOptionMap := common.OptionMap
	prevAgentEnabled := operation_setting.GetAgentSetting().Enabled

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.UserSession{},
		&model.Agent{},
		&model.AgentDomain{},
		&model.AgentAuditLog{},
	))

	model.DB = db
	common.RedisEnabled = false
	common.GitHubOAuthEnabled = true
	common.TopUpLink = "https://mainsite-pay.example.com"
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	common.OptionMap["Notice"] = "Main site global notice"
	common.OptionMapRWMutex.Unlock()
	operation_setting.GetAgentSetting().Enabled = true
	middleware.InvalidateAgentDomainCache()
	service.InvalidateAgentDomainCacheHook = middleware.InvalidateAgentDomainCache

	t.Cleanup(func() {
		model.DB = prevDB
		common.RedisEnabled = prevRedis
		common.GitHubOAuthEnabled = prevGitHub
		common.TopUpLink = prevTopUpLink
		common.OptionMapRWMutex.Lock()
		common.OptionMap = prevOptionMap
		common.OptionMapRWMutex.Unlock()
		operation_setting.GetAgentSetting().Enabled = prevAgentEnabled
		middleware.InvalidateAgentDomainCache()
	})

	owner := &model.User{
		Username: "merchant_owner", Password: "password123", DisplayName: "owner",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, owner.Insert(0))

	merchant, err := service.CreatePlatformAgent(service.CreateAgentInput{
		OperatorUserId: 1, TargetUserId: owner.Id, Type: model.AgentTypeReseller, Name: "StarShop",
	})
	require.NoError(t, err)

	dom, err := service.BindAgentDomain(owner.Id, "star.example.com")
	require.NoError(t, err)
	require.NoError(t, model.MarkAgentDomainVerified(dom.Id))
	require.NoError(t, service.UpdateAgentDomainBranding(owner.Id, dom.Id, &model.AgentDomain{
		SiteName:      "Star AI Cloud",
		SiteLogo:      "/agent-assets/1/logo-1-abc.png",
		BrandColor:    "#10b981",
		Notice:        "Star exclusive notice",
		Announcements: `[{"title":"Welcome","content":"Star site online","type":"default"}]`,
		DocsLink:      "https://docs.star.example.com",
		PurchaseUrl:   "https://shop.star.example.com/cards",
	}))

	subUser := &model.User{
		Username: "star_customer", Password: "password123", DisplayName: "sub",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default",
		ParentAgentId: merchant.Id, AuthVersion: 1,
	}
	require.NoError(t, subUser.Insert(0))

	r := gin.New()
	r.Use(middleware.AgentDomainResolver())
	r.GET("/internal/caddy/ask", CaddyAskAgentDomain)
	r.GET("/api/status", GetStatus)
	r.GET("/api/notice", GetNotice)
	r.GET("/api/user/topup/info", GetTopUpInfo)

	// 1. 访问商户白标域名：品牌、专属公告、文档链接、购买链接全量生效，且主站 GitHub OAuth 被剥离
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqStatus.Host = "star.example.com"
	wStatus := httptest.NewRecorder()
	r.ServeHTTP(wStatus, reqStatus)
	require.Equal(t, http.StatusOK, wStatus.Code)

	var statusResp struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wStatus.Body.Bytes(), &statusResp))
	assert.Equal(t, true, statusResp.Data["agent_site"])
	assert.Equal(t, "Star AI Cloud", statusResp.Data["system_name"])
	assert.Equal(t, "https://docs.star.example.com", statusResp.Data["docs_link"])
	assert.Equal(t, "https://shop.star.example.com/cards", statusResp.Data["purchase_url"])
	assert.Equal(t, false, statusResp.Data["github_oauth"], "白标站不得泄漏主站第三方 OAuth 入口")

	// 2. 商户专属 /api/notice 不泄漏主站公告
	reqNotice := httptest.NewRequest(http.MethodGet, "/api/notice", nil)
	reqNotice.Host = "star.example.com"
	wNotice := httptest.NewRecorder()
	r.ServeHTTP(wNotice, reqNotice)
	assert.Contains(t, wNotice.Body.String(), "Star exclusive notice")
	assert.NotContains(t, wNotice.Body.String(), "Main site global notice")

	// 3. 钱包 /api/user/topup/info 返回商户配置的购买引导链接，不泄漏主站充值外链
	reqTopup := httptest.NewRequest(http.MethodGet, "/api/user/topup/info", nil)
	reqTopup.Host = "star.example.com"
	wTopup := httptest.NewRecorder()
	r.ServeHTTP(wTopup, reqTopup)
	assert.Contains(t, wTopup.Body.String(), "https://shop.star.example.com/cards")
	assert.NotContains(t, wTopup.Body.String(), "mainsite-pay.example.com")

	// 4. 子用户尝试在主站（main.example.com）调用 setupLogin 会被域名隔离拦截 403；在所属白标域名（star.example.com）登录返回 200
	wMainLogin := httptest.NewRecorder()
	cMain, _ := gin.CreateTestContext(wMainLogin)
	cMain.Request = httptest.NewRequest(http.MethodPost, "/api/user/login", strings.NewReader("{}"))
	cMain.Request.Host = "main.example.com"
	setupLogin(subUser, nil, cMain)
	assert.Equal(t, http.StatusForbidden, wMainLogin.Code)

	require.NoError(t, model.DB.AutoMigrate(&model.UserSession{}, &model.AuditLog{}, &model.TwoFA{}, &model.PasskeyCredential{}))
	wWlLogin := httptest.NewRecorder()
	cWl, _ := gin.CreateTestContext(wWlLogin)
	cWl.Request = httptest.NewRequest(http.MethodPost, "/api/user/login", strings.NewReader("{}"))
	cWl.Request.Host = "star.example.com"
	common.SetContextKey(cWl, constant.ContextKeyAgentId, merchant.Id)
	setupLogin(subUser, nil, cWl)
	assert.Equal(t, http.StatusOK, wWlLogin.Code, "子用户在所属白标域名必须成功完成登录会话建立")

	// 5. Caddy on_demand_tls 回环校验：仅本机回环 + 平台自身解析域名（默认 models.one）或已验证活跃商户域名返回 200
	reqAskPlatform := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=models.one", nil)
	reqAskPlatform.RemoteAddr = "127.0.0.1:54321"
	wAskPlatform := httptest.NewRecorder()
	r.ServeHTTP(wAskPlatform, reqAskPlatform)
	assert.Equal(t, http.StatusOK, wAskPlatform.Code)

	reqAskOk := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=star.example.com", nil)
	reqAskOk.RemoteAddr = "127.0.0.1:54321"
	wAskOk := httptest.NewRecorder()
	r.ServeHTTP(wAskOk, reqAskOk)
	assert.Equal(t, http.StatusOK, wAskOk.Code)

	reqAskUnknown := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=unknown.example.com", nil)
	reqAskUnknown.RemoteAddr = "127.0.0.1:54321"
	wAskUnknown := httptest.NewRecorder()
	r.ServeHTTP(wAskUnknown, reqAskUnknown)
	assert.Equal(t, http.StatusNotFound, wAskUnknown.Code)

	reqAskExternal := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=star.example.com", nil)
	reqAskExternal.RemoteAddr = "8.8.8.8:54321"
	wAskExternal := httptest.NewRecorder()
	r.ServeHTTP(wAskExternal, reqAskExternal)
	assert.Equal(t, http.StatusForbidden, wAskExternal.Code)
}

func TestAgentStrictDirectDownstreamAndSuperAdminOnlyVisibility(t *testing.T) {
	gin.SetMode(gin.TestMode)

	prevDB := model.DB
	prevRedis := common.RedisEnabled
	prevAgentEnabled := operation_setting.GetAgentSetting().Enabled

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Agent{},
		&model.AgentDomain{},
		&model.AgentGroupCost{},
		&model.AgentGroupSell{},
		&model.AgentEarningsOutbox{},
		&model.AgentLedger{},
		&model.AgentAuditLog{},
	))
	model.DB = db
	common.RedisEnabled = false
	operation_setting.GetAgentSetting().Enabled = true
	service.InvalidateAgentPricingCache()
	t.Cleanup(func() {
		model.DB = prevDB
		common.RedisEnabled = prevRedis
		operation_setting.GetAgentSetting().Enabled = prevAgentEnabled
	})

	seedU := func(name string, role, parentAgentId int) *model.User {
		u := &model.User{
			Username:      name,
			Password:      "$2a$10$abcdefghijklmnopqrstuv",
			DisplayName:   name,
			Role:          role,
			Status:        common.UserStatusEnabled,
			ParentAgentId: parentAgentId,
			AffCode:       common.GetRandomString(6),
			Group:         "default",
			Quota:         1_000_000,
		}
		require.NoError(t, db.Create(u).Error)
		return u
	}

	rootAdmin := seedU("root_u", common.RoleRootUser, 0)
	regularAdmin := seedU("staff_admin", common.RoleAdminUser, 0)
	owner1 := seedU("owner_l1", common.RoleCommonUser, 0)
	a1, err := service.CreatePlatformAgent(service.CreateAgentInput{
		OperatorUserId: rootAdmin.Id, TargetUserId: owner1.Id, Type: model.AgentTypeReseller, Name: "L1",
	})
	require.NoError(t, err)
	require.NoError(t, service.SetPlatformAgentCostRate(rootAdmin.Id, a1.Id, "default", 1.0))

	owner2 := seedU("owner_l2", common.RoleCommonUser, a1.Id)
	a2, err := service.CreateSubAgent(service.CreateAgentInput{
		OperatorUserId: owner1.Id, TargetUserId: owner2.Id, Type: model.AgentTypeReseller, Name: "L2",
	})
	require.NoError(t, err)
	require.NoError(t, service.SetChildCostRate(owner1.Id, a2.Id, "default", 1.2))

	owner3 := seedU("owner_l3", common.RoleCommonUser, a2.Id)
	a3, err := service.CreateSubAgent(service.CreateAgentInput{
		OperatorUserId: owner2.Id, TargetUserId: owner3.Id, Type: model.AgentTypeReseller, Name: "L3",
	})
	require.NoError(t, err)
	require.NoError(t, service.SetChildCostRate(owner2.Id, a3.Id, "default", 1.5))
	require.NoError(t, service.SetOwnSellRate(owner3.Id, "default", 2.0))

	subUser3 := seedU("end_buyer_l3", common.RoleCommonUser, a3.Id)

	// 1. 普通管理员（RoleAdminUser=10）调用 GetAllUsers 只能看到平台直属用户（parent_agent_id=0），无法穿透各级代理下级用户；仅超管可见全部
	wStaffUsers := httptest.NewRecorder()
	cStaffUsers, _ := gin.CreateTestContext(wStaffUsers)
	cStaffUsers.Request = httptest.NewRequest(http.MethodGet, "/api/user/?p=1&page_size=50", nil)
	cStaffUsers.Set("id", regularAdmin.Id)
	cStaffUsers.Set("role", common.RoleAdminUser)
	GetAllUsers(cStaffUsers)
	assert.NotContains(t, wStaffUsers.Body.String(), "end_buyer_l3")
	assert.NotContains(t, wStaffUsers.Body.String(), "owner_l2")
	assert.Contains(t, wStaffUsers.Body.String(), "owner_l1")

	wRootUsers := httptest.NewRecorder()
	cRootUsers, _ := gin.CreateTestContext(wRootUsers)
	cRootUsers.Request = httptest.NewRequest(http.MethodGet, "/api/user/?p=1&page_size=50", nil)
	cRootUsers.Set("id", rootAdmin.Id)
	cRootUsers.Set("role", common.RoleRootUser)
	GetAllUsers(cRootUsers)
	assert.Contains(t, wRootUsers.Body.String(), "end_buyer_l3")
	assert.Contains(t, wRootUsers.Body.String(), "owner_l2")

	// 2. 超管 /api/agent/admin/list 默认 scope=direct 只展示一级直属 L1（child_agent_count=1），scope=all 展示全部 3 层
	wAdminDirect := httptest.NewRecorder()
	cAdminDirect, _ := gin.CreateTestContext(wAdminDirect)
	cAdminDirect.Request = httptest.NewRequest(http.MethodGet, "/api/agent/admin/list?scope=direct", nil)
	cAdminDirect.Set("id", rootAdmin.Id)
	cAdminDirect.Set("role", common.RoleRootUser)
	GetAdminAgentList(cAdminDirect)
	assert.Contains(t, wAdminDirect.Body.String(), `"name":"L1"`)
	assert.NotContains(t, wAdminDirect.Body.String(), `"name":"L2"`)
	assert.Contains(t, wAdminDirect.Body.String(), `"child_agent_count":1`)

	wAdminAll := httptest.NewRecorder()
	cAdminAll, _ := gin.CreateTestContext(wAdminAll)
	cAdminAll.Request = httptest.NewRequest(http.MethodGet, "/api/agent/admin/list?scope=all", nil)
	cAdminAll.Set("id", rootAdmin.Id)
	cAdminAll.Set("role", common.RoleRootUser)
	GetAdminAgentList(cAdminAll)
	assert.Contains(t, wAdminAll.Body.String(), `"name":"L1"`)
	assert.Contains(t, wAdminAll.Body.String(), `"name":"L2"`)
	assert.Contains(t, wAdminAll.Body.String(), `"name":"L3"`)

	// 3. L1 调 GetChildAgents 只能看到直接下级 L2（看不到孙级 L3），且分润流水中绝不泄漏 L3 终端客户 subUser3 的 ID
	wL1Children := httptest.NewRecorder()
	cL1Children, _ := gin.CreateTestContext(wL1Children)
	cL1Children.Request = httptest.NewRequest(http.MethodGet, "/api/agent/children", nil)
	cL1Children.Set("id", owner1.Id)
	GetChildAgents(cL1Children)
	assert.Contains(t, wL1Children.Body.String(), `"name":"L2"`)
	assert.NotContains(t, wL1Children.Body.String(), `"name":"L3"`)

	info := &relaycommon.RelayInfo{UserId: subUser3.Id, UsingGroup: "default"}
	service.EnsureAgentPricing(info)
	service.RecordAgentConsumeEarnings(info, 200_000)
	service.SettleAgentEarningsOnce()

	wL1Ledger := httptest.NewRecorder()
	cL1Ledger, _ := gin.CreateTestContext(wL1Ledger)
	cL1Ledger.Request = httptest.NewRequest(http.MethodGet, "/api/agent/ledger", nil)
	cL1Ledger.Set("id", owner1.Id)
	GetAgentLedger(cL1Ledger)
	var ledgerResp struct {
		Success bool                  `json:"success"`
		Data    []agentLedgerItemView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wL1Ledger.Body.Bytes(), &ledgerResp))
	require.Len(t, ledgerResp.Data, 1)
	assert.Equal(t, owner2.Id, ledgerResp.Data[0].CounterpartyUserId, "L1 只能看到直接下级 L2 拥有者，绝不暴露 L3 终端客户 ID")
	assert.NotEqual(t, subUser3.Id, ledgerResp.Data[0].CounterpartyUserId)

	// 4. 折上折定价接口返回 platform_group_ratio，且白标访客 / 登录终端用户在 /api/user/groups 看到折后实际倍率
	prevVip, hadVip := ratio_setting.GetGroupRatioSetting().GroupRatio.Get("vip")
	if !hadVip {
		prevVip = 1.0
	}
	ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", 0.5)
	t.Cleanup(func() {
		ratio_setting.GetGroupRatioSetting().GroupRatio.Set("vip", prevVip)
	})
	require.NoError(t, service.SetPlatformAgentCostRate(rootAdmin.Id, a1.Id, "vip", 0.8))
	require.NoError(t, service.SetChildCostRate(owner1.Id, a2.Id, "vip", 0.9))
	require.NoError(t, service.SetChildCostRate(owner2.Id, a3.Id, "vip", 1.0))
	require.NoError(t, service.SetOwnSellRate(owner3.Id, "vip", 1.2))

	wSelfPricing := httptest.NewRecorder()
	cSelfPricing, _ := gin.CreateTestContext(wSelfPricing)
	cSelfPricing.Request = httptest.NewRequest(http.MethodGet, "/api/agent/pricing", nil)
	cSelfPricing.Set("id", owner3.Id)
	GetSelfAgentPricing(cSelfPricing)
	assert.Contains(t, wSelfPricing.Body.String(), `"platform_group_ratio":0.5`)

	wUserGroups := httptest.NewRecorder()
	cUserGroups, _ := gin.CreateTestContext(wUserGroups)
	cUserGroups.Request = httptest.NewRequest(http.MethodGet, "/api/user/groups", nil)
	cUserGroups.Set("id", subUser3.Id)
	GetUserGroups(cUserGroups)
	assert.Contains(t, wUserGroups.Body.String(), `"ratio":0.6`, "vip 分组终端倍率应为 0.5 × 1.2 = 0.6")

	// 5. 保密性红线回归：上级未给下级配置进货价前，下级在任何接口（/api/agent/pricing、/api/user/groups、自用计费、设卖价）绝不可看到或继承上级的进货价
	ownerUnpriced := seedU("owner_l2_unpriced", common.RoleCommonUser, a1.Id)
	aUnpriced, err := service.CreateSubAgent(service.CreateAgentInput{
		OperatorUserId: owner1.Id, TargetUserId: ownerUnpriced.Id, Type: model.AgentTypeReseller, Name: "L2-Unpriced",
	})
	require.NoError(t, err)
	require.NoError(t, service.SetOwnSellRate(owner1.Id, "vip", 1.1))

	_, okEff := service.EffectiveCostRate(aUnpriced, "vip")
	assert.False(t, okEff, "未显式配置进货价的下级绝不可继承上级进货价")
	assert.ErrorIs(t, service.SetOwnSellRate(ownerUnpriced.Id, "vip", 1.0), service.ErrAgentCostNotSet)

	wUnpricedPricing := httptest.NewRecorder()
	cUnpricedPricing, _ := gin.CreateTestContext(wUnpricedPricing)
	cUnpricedPricing.Request = httptest.NewRequest(http.MethodGet, "/api/agent/pricing", nil)
	cUnpricedPricing.Set("id", ownerUnpriced.Id)
	GetSelfAgentPricing(cUnpricedPricing)
	assert.NotContains(t, wUnpricedPricing.Body.String(), `"vip"`, "未分配进货价的分组不得出现在下级「我的定价」中")
	assert.NotContains(t, wUnpricedPricing.Body.String(), `0.8`, "绝不得泄露上级 0.8 的进货价")

	// 下级拥有者自用/查分组倍率时，未配进货价前只按上级的公开零售价（0.5 × 1.1 = 0.55），绝不按上级的进货价（0.5 × 0.8 = 0.40）
	unpricedChain := service.ResolveAgentPricing(ownerUnpriced.Id, "vip")
	require.True(t, unpricedChain.Applies)
	assert.False(t, unpricedChain.SelfUse)
	assert.InDelta(t, 0.55, unpricedChain.PaidRate, 1e-9)

	// 上级未设公开零售价的 default 分组，下级未配进货价前直接回落平台标准价（Applies=false）
	unpricedDefault := service.ResolveAgentPricing(ownerUnpriced.Id, "default")
	assert.False(t, unpricedDefault.Applies)
}
