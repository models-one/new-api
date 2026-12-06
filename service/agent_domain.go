package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
)

var (
	ErrAgentDomainInvalid  = errors.New("域名格式不合法")
	ErrAgentDomainReserved = errors.New("不可绑定平台主站或接入解析域名")
	ErrAgentDomainTaken    = errors.New("该域名已被绑定")
	ErrAgentDomainNotMine  = errors.New("域名不存在或不属于当前商户")
	ErrAgentDomainNotAllow = errors.New("仅建站型商户可绑定域名")
	ErrAgentDomainVerify   = errors.New("域名 TXT 记录校验未通过")
	ErrAgentExternalLink   = errors.New("外链地址必须以 http://、https:// 或 / 开头")
	ErrAgentLogoTooLarge   = errors.New("Logo 图片不能超过 2MB")
	ErrAgentLogoType       = errors.New("仅支持 PNG、JPG、WebP 格式图片（禁止 SVG）")
)

const (
	agentLogoMaxBytes   = 2 * 1024 * 1024
	agentVerifySubLabel = "_domain-verify."
)

var (
	domainLabelPattern      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	safeAssetFileRegex      = regexp.MustCompile(`^logo-[0-9]+-[a-zA-Z0-9]+\.(png|jpg|webp)$`)
	dangerousHtmlBlockRegex = regexp.MustCompile(`(?is)<\s*(script|iframe|object|embed|applet)\b[^>]*>.*?<\s*/\s*(script|iframe|object|embed|applet)\s*>`)
	dangerousHtmlRegex      = regexp.MustCompile(`(?is)<\s*/?\s*(script|iframe|object|embed|applet|meta|base)\b[^>]*>|on[a-z]+\s*=|javascript\s*:`)
	dangerousCssRegex       = regexp.MustCompile(`(?is)<\s*/?\s*style\b|@import\b|expression\s*\(|javascript\s*:|url\s*\(\s*['"]?\s*(javascript|data\s*:\s*text/html)`)
)

// NormalizeAgentDomain 规整并校验域名格式：支持顶级域名（如 example.com）与各级子域名（如 api.example.com），
// 自动剥离粘贴带入的 http(s):// 与末尾斜杠，统一小写、去端口与尾点，拒绝 IP、localhost 与单段主机名。
func NormalizeAgentDomain(raw string) (string, error) {
	host := strings.TrimSpace(strings.ToLower(raw))
	if host == "" {
		return "", ErrAgentDomainInvalid
	}
	if strings.HasPrefix(host, "https://") {
		host = strings.TrimPrefix(host, "https://")
	} else if strings.HasPrefix(host, "http://") {
		host = strings.TrimPrefix(host, "http://")
	}
	host = strings.TrimSuffix(host, "/")
	if strings.Contains(host, "://") || strings.ContainsAny(host, "/?#\\") {
		return "", ErrAgentDomainInvalid
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) == 0 || len(host) > 253 {
		return "", ErrAgentDomainInvalid
	}
	if net.ParseIP(host) != nil || host == "localhost" {
		return "", ErrAgentDomainInvalid
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", ErrAgentDomainInvalid
	}
	for _, label := range labels {
		if !domainLabelPattern.MatchString(label) {
			return "", ErrAgentDomainInvalid
		}
	}
	return host, nil
}

// SanitizeBrandHTML 剥离自定义首页内容与页脚中的危险脚本块、标签与事件内联属性，防止存储型 XSS。
func SanitizeBrandHTML(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := dangerousHtmlBlockRegex.ReplaceAllString(trimmed, "")
	return strings.TrimSpace(dangerousHtmlRegex.ReplaceAllString(cleaned, ""))
}

// SanitizeBrandCSS 剥离自定义 CSS 中的 </style> 闭合逃逸、@import 与脚本伪协议。
func SanitizeBrandCSS(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return dangerousCssRegex.ReplaceAllString(trimmed, "")
}

func validateOptionalSafeLink(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return trimmed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", ErrAgentExternalLink
	}
	return trimmed, nil
}

// AgentAnnouncementItem 商户站点公告条目。
type AgentAnnouncementItem struct {
	Title       string `json:"title"`
	Content     string `json:"content"`
	PublishDate string `json:"publishDate,omitempty"`
	Type        string `json:"type,omitempty"`
}

func sanitizeAnnouncementsJSON(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	var items []AgentAnnouncementItem
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return "", errors.New("公告列表格式不合法")
	}
	cleaned := make([]AgentAnnouncementItem, 0, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		content := SanitizeBrandHTML(item.Content)
		if title == "" && content == "" {
			continue
		}
		typ := strings.TrimSpace(item.Type)
		switch typ {
		case "default", "ongoing", "warning", "important":
		default:
			typ = "default"
		}
		cleaned = append(cleaned, AgentAnnouncementItem{
			Title:       title,
			Content:     content,
			PublishDate: strings.TrimSpace(item.PublishDate),
			Type:        typ,
		})
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// BindAgentDomain 为商户绑定一个新白标域名（初始未验证，需通过 DNS TXT 校验后才生效）。
func BindAgentDomain(operatorUserId int, domain string) (*model.AgentDomain, error) {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return nil, err
	}
	if agent.Status != model.AgentStatusActive {
		return nil, ErrAgentInactive
	}
	if agent.Type != model.AgentTypeReseller {
		return nil, ErrAgentDomainNotAllow
	}
	normalized, err := NormalizeAgentDomain(domain)
	if err != nil {
		return nil, err
	}
	if IsPlatformOwnDomain(normalized) {
		return nil, ErrAgentDomainReserved
	}

	row := &model.AgentDomain{
		AgentId:     agent.Id,
		Domain:      normalized,
		VerifyToken: "newapi-agent-verify=" + common.GetRandomString(24),
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		existing, err := model.GetAgentDomainByName(tx, normalized)
		if err != nil {
			return err
		}
		if existing != nil {
			return ErrAgentDomainTaken
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId: agent.Id, OperatorUserId: operatorUserId,
			Action: model.AgentAuditActionBindDomain, TargetType: "domain", TargetId: normalized,
		})
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

var publicTXTResolvers = []string{"223.5.5.5:53", "1.1.1.1:53", "8.8.8.8:53"}

func defaultLookupAgentDomainTXT(host string) ([]string, error) {
	records, err := net.LookupTXT(host)
	if err == nil && len(records) > 0 {
		return records, nil
	}
	// 当本机递归缓存了刚添加记录前的 NXDOMAIN 时，回退直连公共 DNS 实时拉取 TXT 记录。
	var merged []string
	var lastErr = err
	for _, ns := range publicTXTResolvers {
		nsAddr := ns
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 2 * time.Second}
				return d.DialContext(ctx, network, nsAddr)
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		res, qErr := resolver.LookupTXT(ctx, host)
		cancel()
		if qErr == nil && len(res) > 0 {
			merged = append(merged, res...)
		} else if qErr != nil {
			lastErr = qErr
		}
	}
	if len(merged) > 0 {
		return merged, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no TXT records found")
	}
	return nil, lastErr
}

// lookupAgentDomainTXT 可在单测中注入自定义 DNS 查询。
var lookupAgentDomainTXT = defaultLookupAgentDomainTXT

// VerifyAgentDomain 校验域名归属：支持主域名 @ TXT 记录或子记录 _domain-verify.<domain> TXT 记录。
func VerifyAgentDomain(operatorUserId, domainId int) error {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return err
	}
	row, err := model.GetAgentDomainById(domainId)
	if err != nil || row.AgentId != agent.Id {
		return ErrAgentDomainNotMine
	}
	if row.Verified {
		return nil
	}
	if !verifyDomainToken(row.Domain, row.VerifyToken) {
		return fmt.Errorf("%w：请为 %s（或 %s%s）添加 TXT 记录 %s",
			ErrAgentDomainVerify, row.Domain, agentVerifySubLabel, row.Domain, row.VerifyToken)
	}
	if err := model.MarkAgentDomainVerified(row.Id); err != nil {
		return err
	}
	InvalidateAgentDomainCacheHook()
	return nil
}

func verifyDomainToken(domain, token string) bool {
	if matchTXTRecord(agentVerifySubLabel+domain, token) {
		return true
	}
	return matchTXTRecord(domain, token)
}

func matchTXTRecord(host, token string) bool {
	records, err := lookupAgentDomainTXT(host)
	if err != nil {
		return false
	}
	for _, record := range records {
		trimmed := strings.Trim(strings.TrimSpace(record), "\"")
		if trimmed == token || trimmed == "domain-verify="+strings.TrimPrefix(token, "newapi-agent-verify=") {
			return true
		}
	}
	return false
}

// UpdateAgentDomainBranding 更新商户域名的白标品牌、专属公告与外链配置（统一做 XSS 净化与外链协议校验）。
func UpdateAgentDomainBranding(operatorUserId, domainId int, patch *model.AgentDomain) error {
	if patch == nil {
		return errors.New("品牌配置不能为空")
	}
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return err
	}
	if agent.Status != model.AgentStatusActive {
		return ErrAgentInactive
	}
	row, err := model.GetAgentDomainById(domainId)
	if err != nil || row.AgentId != agent.Id {
		return ErrAgentDomainNotMine
	}

	docsLink, err := validateOptionalSafeLink(patch.DocsLink)
	if err != nil {
		return fmt.Errorf("文档链接不合法: %w", err)
	}
	purchaseUrl, err := validateOptionalSafeLink(patch.PurchaseUrl)
	if err != nil {
		return fmt.Errorf("购买/充值链接不合法: %w", err)
	}
	logoUrl, err := validateOptionalSafeLink(patch.SiteLogo)
	if err != nil {
		return fmt.Errorf("Logo 地址不合法: %w", err)
	}
	announcementsJSON, err := sanitizeAnnouncementsJSON(patch.Announcements)
	if err != nil {
		return err
	}

	sanitized := &model.AgentDomain{
		SiteName:       strings.TrimSpace(patch.SiteName),
		SiteLogo:       logoUrl,
		BrandColor:     strings.TrimSpace(patch.BrandColor),
		CustomCss:      SanitizeBrandCSS(patch.CustomCss),
		HomeContent:    SanitizeBrandHTML(patch.HomeContent),
		FooterHtml:     SanitizeBrandHTML(patch.FooterHtml),
		Notice:         SanitizeBrandHTML(patch.Notice),
		Announcements:  announcementsJSON,
		DocsLink:       docsLink,
		PurchaseUrl:    purchaseUrl,
		SeoTitle:       strings.TrimSpace(patch.SeoTitle),
		SeoDescription: strings.TrimSpace(patch.SeoDescription),
		SeoKeywords:    strings.TrimSpace(patch.SeoKeywords),
	}

	if err := model.UpdateAgentDomainBranding(row.Id, sanitized); err != nil {
		return err
	}
	_ = model.RecordAgentAudit(nil, &model.AgentAuditLog{
		AgentId:        agent.Id,
		OperatorUserId: operatorUserId,
		Action:         model.AgentAuditActionUpdateBranding,
		TargetType:     "domain",
		TargetId:       row.Domain,
		NewValue:       sanitized.SiteName,
	})
	InvalidateAgentDomainCacheHook()
	return nil
}

// UnbindAgentDomain 解绑域名。
func UnbindAgentDomain(operatorUserId, domainId int) error {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return err
	}
	row, err := model.GetAgentDomainById(domainId)
	if err != nil || row.AgentId != agent.Id {
		return ErrAgentDomainNotMine
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.AgentDomain{}, "id = ?", row.Id).Error; err != nil {
			return err
		}
		return model.RecordAgentAudit(tx, &model.AgentAuditLog{
			AgentId: agent.Id, OperatorUserId: operatorUserId,
			Action: model.AgentAuditActionUnbindDomain, TargetType: "domain", TargetId: row.Domain,
		})
	})
	if err != nil {
		return err
	}
	InvalidateAgentDomainCacheHook()
	return nil
}

// AgentUploadBaseDir 返回商户静态资源本地落盘根目录。
func AgentUploadBaseDir() string {
	if custom := strings.TrimSpace(os.Getenv("AGENT_UPLOAD_DIR")); custom != "" {
		return custom
	}
	return filepath.Join("data", "agent-uploads")
}

// SaveAgentLogoUpload 校验二进制魔数并保存商户上传的站点 Logo（仅允许 PNG/JPEG/WebP，严禁 SVG 防存储型 XSS）。
func SaveAgentLogoUpload(operatorUserId int, r io.Reader, ip string) (string, error) {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return "", err
	}
	if agent.Status != model.AgentStatusActive {
		return "", ErrAgentInactive
	}
	if agent.Type != model.AgentTypeReseller {
		return "", ErrAgentDomainNotAllow
	}

	data, err := io.ReadAll(io.LimitReader(r, agentLogoMaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", ErrAgentLogoType
	}
	if len(data) > agentLogoMaxBytes {
		return "", ErrAgentLogoTooLarge
	}

	mimeType := http.DetectContentType(data)
	var ext string
	switch mimeType {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	default:
		return "", ErrAgentLogoType
	}

	// 二次拦截伪造头里夹带 SVG/HTML 脚本片段的情况
	sniffLower := strings.ToLower(string(data[:min(len(data), 512)]))
	if strings.Contains(sniffLower, "<svg") || strings.Contains(sniffLower, "<script") {
		return "", ErrAgentLogoType
	}

	filename := fmt.Sprintf("logo-%d-%s%s", common.GetTimestamp(), common.GetRandomString(10), ext)
	dir := filepath.Join(AgentUploadBaseDir(), strconv.Itoa(agent.Id))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	fullPath := filepath.Join(dir, filename)
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", err
	}

	publicPath := fmt.Sprintf("/agent-assets/%d/%s", agent.Id, filename)
	_ = model.RecordAgentAudit(nil, &model.AgentAuditLog{
		AgentId:        agent.Id,
		OperatorUserId: operatorUserId,
		Action:         model.AgentAuditActionUploadLogo,
		TargetType:     "logo",
		TargetId:       filename,
		NewValue:       publicPath,
		Ip:             ip,
	})
	return publicPath, nil
}

// ResolveSafeAgentAssetPath 校验并返回安全的商户静态资源磁盘路径，阻止路径穿越。
func ResolveSafeAgentAssetPath(agentIdStr, filename string) (string, bool) {
	agentId, err := strconv.Atoi(agentIdStr)
	if err != nil || agentId <= 0 {
		return "", false
	}
	if filepath.Base(filename) != filename || !safeAssetFileRegex.MatchString(filename) {
		return "", false
	}
	return filepath.Join(AgentUploadBaseDir(), strconv.Itoa(agentId), filename), true
}

// InvalidateAgentDomainCacheHook 由 middleware 注册，避免 service 反向依赖 middleware。
var InvalidateAgentDomainCacheHook = func() {}

// IsPlatformOwnDomain 判断域名是否为平台自身主站域名或配置的 CNAME 解析接入域名（禁止被商户抢绑，且允许 Caddy 自动签发证书）。
func IsPlatformOwnDomain(domain string) bool {
	normalized, err := NormalizeAgentDomain(domain)
	if err != nil {
		return false
	}
	target := operation_setting.GetAgentServerTarget()
	if targetDomain, tErr := NormalizeAgentDomain(target); tErr == nil && normalized == targetDomain {
		return true
	}
	if srvDomain, sErr := NormalizeAgentDomain(system_setting.ServerAddress); sErr == nil && normalized == srvDomain {
		return true
	}
	return false
}

// AgentDnsServerInfo 供商户前端展示的平台解析配置说明。
type AgentDnsServerInfo struct {
	ServerTarget      string `json:"server_target"`
	RecommendedRecord string `json:"recommended_record"`
	VerifySubdomain   string `json:"verify_subdomain"`
	VerifyTokenPrefix string `json:"verify_token_prefix"`
}

func GetAgentDnsServerInfo() AgentDnsServerInfo {
	target := operation_setting.GetAgentServerTarget()
	recType := "CNAME"
	if net.ParseIP(target) != nil {
		recType = "A"
	}
	return AgentDnsServerInfo{
		ServerTarget:      target,
		RecommendedRecord: recType,
		VerifySubdomain:   "_domain-verify",
		VerifyTokenPrefix: "newapi-agent-verify=",
	}
}

// AgentSiteBranding 某个已验证白标域名对外呈现的完整站点品牌、公告与外链信息。
type AgentSiteBranding struct {
	AgentId        int                     `json:"agent_id"`
	SiteName       string                  `json:"site_name"`
	SiteLogo       string                  `json:"site_logo"`
	BrandColor     string                  `json:"brand_color"`
	CustomCss      string                  `json:"custom_css"`
	HomeContent    string                  `json:"home_content"`
	FooterHtml     string                  `json:"footer_html"`
	Notice         string                  `json:"notice"`
	Announcements  []AgentAnnouncementItem `json:"announcements"`
	DocsLink       string                  `json:"docs_link"`
	PurchaseUrl    string                  `json:"purchase_url"`
	SeoTitle       string                  `json:"seo_title"`
	SeoDescription string                  `json:"seo_description"`
	SeoKeywords    string                  `json:"seo_keywords"`
}

// GetAgentSiteBranding 取某商户白标域名的站点品牌，供 /api/status、/api/notice、邮件署名等使用。
func GetAgentSiteBranding(agentId int, host string) (*AgentSiteBranding, bool) {
	if agentId <= 0 {
		return nil, false
	}
	if err := ValidateAgentChainActive(agentId); err != nil {
		return nil, false
	}
	normalized, err := NormalizeAgentDomain(host)
	if err != nil {
		return nil, false
	}
	row, err := model.GetVerifiedAgentDomain(normalized)
	if err != nil || row == nil || row.AgentId != agentId {
		return nil, false
	}
	var anns []AgentAnnouncementItem
	if strings.TrimSpace(row.Announcements) != "" {
		_ = json.Unmarshal([]byte(row.Announcements), &anns)
	}
	if anns == nil {
		anns = []AgentAnnouncementItem{}
	}
	for i := range anns {
		if anns[i].Title != "" && !strings.HasPrefix(anns[i].Content, "【"+anns[i].Title+"】") {
			if anns[i].Content != "" {
				anns[i].Content = "【" + anns[i].Title + "】" + anns[i].Content
			} else {
				anns[i].Content = anns[i].Title
			}
		}
	}
	return &AgentSiteBranding{
		AgentId:        row.AgentId,
		SiteName:       row.SiteName,
		SiteLogo:       row.SiteLogo,
		BrandColor:     row.BrandColor,
		CustomCss:      row.CustomCss,
		HomeContent:    row.HomeContent,
		FooterHtml:     row.FooterHtml,
		Notice:         row.Notice,
		Announcements:  anns,
		DocsLink:       row.DocsLink,
		PurchaseUrl:    row.PurchaseUrl,
		SeoTitle:       row.SeoTitle,
		SeoDescription: row.SeoDescription,
		SeoKeywords:    row.SeoKeywords,
	}, true
}

// IsVerifiedActiveAgentDomain 检查域名是否已通过 TXT 验证且所属商户整条祖先链均处于活跃状态。
func IsVerifiedActiveAgentDomain(host string) bool {
	normalized, err := NormalizeAgentDomain(host)
	if err != nil {
		return false
	}
	row, err := model.GetVerifiedAgentDomain(normalized)
	if err != nil || row == nil || row.AgentId <= 0 {
		return false
	}
	return ValidateAgentChainActive(row.AgentId) == nil
}

// ListOwnAgentDomains 返回当前商户名下的域名列表。
func ListOwnAgentDomains(operatorUserId int) ([]*model.AgentDomain, error) {
	agent, err := GetOwnedAgent(operatorUserId)
	if err != nil {
		return nil, err
	}
	return model.ListAgentDomains(agent.Id)
}

func AgentIdString(id int) string { return strconv.Itoa(id) }
