package controller

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

type bindAgentDomainRequest struct {
	Domain string `json:"domain"`
}

type agentDomainBrandingRequest struct {
	SiteName       string `json:"site_name"`
	SiteLogo       string `json:"site_logo"`
	BrandColor     string `json:"brand_color"`
	CustomCss      string `json:"custom_css"`
	HomeContent    string `json:"home_content"`
	FooterHtml     string `json:"footer_html"`
	Notice         string `json:"notice"`
	Announcements  string `json:"announcements"`
	DocsLink       string `json:"docs_link"`
	PurchaseUrl    string `json:"purchase_url"`
	SeoTitle       string `json:"seo_title"`
	SeoDescription string `json:"seo_description"`
	SeoKeywords    string `json:"seo_keywords"`
}

// GetAgentDomains 返回当前商户名下的域名列表。
func GetAgentDomains(c *gin.Context) {
	rows, err := service.ListOwnAgentDomains(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

// GetAgentDnsServerInfo 返回平台解析目标与 TXT 验证指引参数。
func GetAgentDnsServerInfo(c *gin.Context) {
	common.ApiSuccess(c, service.GetAgentDnsServerInfo())
}

// BindAgentDomain 为当前商户绑定自定义域名。
func BindAgentDomain(c *gin.Context) {
	var req bindAgentDomainRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	row, err := service.BindAgentDomain(c.GetInt("id"), req.Domain)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"id":           row.Id,
		"domain":       row.Domain,
		"verify_token": row.VerifyToken,
		"verified":     row.Verified,
	})
}

// VerifyAgentDomain 触发 DNS TXT 记录归属校验。
func VerifyAgentDomain(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.VerifyAgentDomain(c.GetInt("id"), id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// UpdateAgentDomainBranding 更新商户站点品牌、专属公告与自定义外链。
func UpdateAgentDomainBranding(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	var req agentDomainBrandingRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	patch := &model.AgentDomain{
		SiteName:       req.SiteName,
		SiteLogo:       req.SiteLogo,
		BrandColor:     req.BrandColor,
		CustomCss:      req.CustomCss,
		HomeContent:    req.HomeContent,
		FooterHtml:     req.FooterHtml,
		Notice:         req.Notice,
		Announcements:  req.Announcements,
		DocsLink:       req.DocsLink,
		PurchaseUrl:    req.PurchaseUrl,
		SeoTitle:       req.SeoTitle,
		SeoDescription: req.SeoDescription,
		SeoKeywords:    req.SeoKeywords,
	}
	if err := service.UpdateAgentDomainBranding(c.GetInt("id"), id, patch); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// UnbindAgentDomain 解绑自定义域名。
func UnbindAgentDomain(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorMsg(c, "请求参数不合法")
		return
	}
	if err := service.UnbindAgentDomain(c.GetInt("id"), id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// UploadAgentLogo 上传商户站点 Logo（multipart/form-data，字段名 file）。
func UploadAgentLogo(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		common.ApiErrorMsg(c, "请选择要上传的图片文件")
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer file.Close()

	publicURL, err := service.SaveAgentLogoUpload(c.GetInt("id"), file, c.ClientIP())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"url": publicURL})
}

// ServeAgentAsset 公开托管商户上传的静态图片（加 nosniff 与 CSP 防护）。
func ServeAgentAsset(c *gin.Context) {
	fullPath, ok := service.ResolveSafeAgentAssetPath(c.Param("agent_id"), c.Param("filename"))
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	c.Header("Cache-Control", "public, max-age=86400")
	c.File(fullPath)
}

// CaddyAskAgentDomain 供同机 Caddy on_demand_tls 反查自定义域名是否已完成 TXT 验证且归属有效活跃商户。
// 仅接受无代理转发头的本机回环调用；有效返回 200，其余返回 403/404。
func CaddyAskAgentDomain(c *gin.Context) {
	if c.GetHeader("X-Forwarded-For") != "" || c.GetHeader("X-Real-IP") != "" {
		c.Status(http.StatusForbidden)
		return
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		host = c.Request.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		c.Status(http.StatusForbidden)
		return
	}
	domain := strings.TrimSpace(strings.ToLower(c.Query("domain")))
	if domain == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	if service.IsPlatformOwnDomain(domain) {
		c.Status(http.StatusOK)
		return
	}
	if !operation_setting.GetAgentSetting().Enabled {
		c.Status(http.StatusNotFound)
		return
	}
	if !service.IsVerifiedActiveAgentDomain(domain) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Status(http.StatusOK)
}
