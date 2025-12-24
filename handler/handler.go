package handler

import (
	"encoding/json"
	"io"
	"io/fs"
	"lark-alert/config"
	"lark-alert/models"
	"lark-alert/parser"
	"lark-alert/store"
	"lark-alert/webhook"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// LarkWebhookBaseURL 飞书/Lark webhook 基础 URL
	LarkWebhookBaseURL = "https://open.larksuite.com/open-apis/bot/v2/hook/"
)

// Handler 请求处理器
type Handler struct {
	Config        *config.Config
	ConfigMu      sync.RWMutex
	ConfigPath    string
	AdminToken    string
	WebhookClient *webhook.Client
	Stats         *store.StatsStore
	Silences      *store.SilenceStore
	StaticFS      fs.FS
}

// NewHandler 创建新的处理器
func NewHandler(cfg *config.Config, configPath string, adminToken string, statsStore *store.StatsStore, silenceStore *store.SilenceStore, staticFS fs.FS) *Handler {
	return &Handler{
		Config:        cfg,
		ConfigPath:    configPath,
		AdminToken:    adminToken,
		WebhookClient: webhook.NewClient(nil),
		Stats:         statsStore,
		Silences:      silenceStore,
		StaticFS:      staticFS,
	}
}

// HandleAlert 统一处理告警（支持参数指定来源和 webhook URL）
func (h *Handler) HandleAlert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "只支持 POST 方法", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		log.Printf("读取请求体失败: %v", err)
		http.Error(w, "读取请求体失败", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// 记录原始请求体，方便用户制作模板
	log.Printf("收到原始请求体: %s", string(body))

	// 从请求参数获取告警源类型（可选）
	sourceParam := r.URL.Query().Get("source")
	var alerts []models.UnifiedAlert
	var source string

	if sourceParam != "" {
		// 如果指定了告警源类型，使用指定的解析器
		switch sourceParam {
		case "grafana":
			alerts, err = parser.ParseGrafanaAlert(body)
			source = "grafana"
		case "prometheus":
			alerts, err = parser.ParsePrometheusAlert(body)
			source = "prometheus"
		default:
			http.Error(w, "不支持的告警源类型，支持: grafana, prometheus", http.StatusBadRequest)
			return
		}
		if err != nil {
			log.Printf("解析 %s 告警失败: %v", sourceParam, err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		// 自动检测并解析告警
		alerts, source, err = parser.DetectAndParse(body)
		if err != nil {
			log.Printf("解析告警失败: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	log.Printf("收到 %s 告警，共 %d 条", source, len(alerts))

	// 从请求参数获取 webhook URL 和 webhook_name
	larkWebURL := r.URL.Query().Get("lark_web_url")
	webhookName := r.URL.Query().Get("webhook_name")

	// 处理每条告警
	successCount := 0
	for i, alert := range alerts {
		// 打印解析后的对象，方便查看变量名
		alertJSON, _ := json.Marshal(alert)
		log.Printf("解析后的告警对象 [%d]: %s", i, string(alertJSON))

		// 确定 webhook URL 和模板
		webhookURL, template := h.determineWebhookURLAndTemplate(larkWebURL, webhookName)
		if webhookURL == "" {
			log.Printf("无法确定 webhook URL，跳过告警")
			continue
		}

		// 检查抑制规则
		if h.Silences != nil && h.Silences.IsSilenced(webhookName, alert.Fingerprint) {
			log.Printf("告警被抑制: %s (fingerprint: %s)", alert.Title, alert.Fingerprint)
			continue
		}

		// 发送告警
		if err := h.WebhookClient.SendAlert(webhookURL, alert, template); err != nil {
			log.Printf("发送告警失败: %v", err)
		} else {
			successCount++
			log.Printf("告警已发送到: %s", webhookURL)

			// 计数统计
			if h.Stats != nil {
				key := alert.Fingerprint
				if key == "" {
					key = buildKey(webhookName, alert)
				}
				h.Stats.Increment(key, store.StatMeta{
					WebhookName: webhookName,
					Source:      alert.Source,
					Title:       alert.Title,
				})
			}
		}
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "success",
		"message": "告警已处理",
		"source":  source,
		"total":   len(alerts),
		"success": successCount,
	})
}

// normalizeLarkWebURL 规范化飞书 webhook URL
// 如果传入的是完整 URL，直接返回；如果只是 ID，则拼接完整 URL
func normalizeLarkWebURL(webhookID string) string {
	if webhookID == "" {
		return ""
	}

	// 如果包含 ://，认为是完整 URL
	if strings.Contains(webhookID, "://") {
		return webhookID
	}

	// 否则认为是 ID，拼接完整 URL
	return LarkWebhookBaseURL + webhookID
}

// determineWebhookURLAndTemplate 确定 webhook URL 和关联的模板
// 优先级：lark_web_url 参数 > webhook_name 参数（从配置查找）
func (h *Handler) determineWebhookURLAndTemplate(larkWebURL, webhookName string) (string, string) {
	// 1. 优先使用请求参数中的 lark_web_url（最高优先级）
	if larkWebURL != "" {
		normalizedURL := normalizeLarkWebURL(larkWebURL)
		log.Printf("使用请求参数中的 webhook URL: %s", normalizedURL)
		return normalizedURL, ""
	}

	// 2. 使用 webhook_name 参数从配置中查找
	if webhookName != "" {
		h.ConfigMu.RLock()
		defer h.ConfigMu.RUnlock()
		webhook, exists := h.Config.Webhooks[webhookName]
		if exists {
			log.Printf("使用 webhook_name 参数: %s", webhookName)
			return webhook.URL, webhook.Template
		}
		log.Printf("webhook_name %s 在配置中不存在", webhookName)
	}

	// 如果都找不到，返回空字符串
	log.Printf("无法找到 webhook URL，请提供 lark_web_url 或 webhook_name 参数")
	return "", ""
}

// buildKey 构造统计 key
func buildKey(webhookName string, alert models.UnifiedAlert) string {
	parts := []string{webhookName, alert.Source, alert.Title, alert.Severity}
	return strings.Join(parts, "|")
}

// --- Admin 区域 ---

// AdminAuth 校验 admin token
func (h *Handler) AdminAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		if token == "" || !strings.HasPrefix(token, "Bearer ") || strings.TrimPrefix(token, "Bearer ") != h.AdminToken {
			http.Error(w, "未授权访问", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// AdminListWebhooks 列出 webhooks
func (h *Handler) AdminListWebhooks(w http.ResponseWriter, r *http.Request) {
	h.ConfigMu.RLock()
	defer h.ConfigMu.RUnlock()
	respondJSON(w, http.StatusOK, h.Config.Webhooks)
}

// AdminCreateWebhook 创建 webhook
func (h *Handler) AdminCreateWebhook(w http.ResponseWriter, r *http.Request) {
	var payload config.WebhookConfig
	name := r.URL.Query().Get("name")
	if name == "" {
		http.Error(w, "name 不能为空", http.StatusBadRequest)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "无效的 JSON", http.StatusBadRequest)
		return
	}

	h.ConfigMu.Lock()
	defer h.ConfigMu.Unlock()
	if h.Config.Webhooks == nil {
		h.Config.Webhooks = make(map[string]config.WebhookConfig)
	}
	h.Config.Webhooks[name] = payload
	if err := config.SaveConfig(h.ConfigPath, h.Config); err != nil {
		http.Error(w, "保存配置失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// AdminUpdateWebhook 更新 webhook
func (h *Handler) AdminUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/admin/webhooks/")
	if name == "" {
		http.Error(w, "name 不能为空", http.StatusBadRequest)
		return
	}
	var payload config.WebhookConfig
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "无效的 JSON", http.StatusBadRequest)
		return
	}

	h.ConfigMu.Lock()
	defer h.ConfigMu.Unlock()
	if _, exists := h.Config.Webhooks[name]; !exists {
		http.Error(w, "未找到该 webhook", http.StatusNotFound)
		return
	}
	h.Config.Webhooks[name] = payload
	if err := config.SaveConfig(h.ConfigPath, h.Config); err != nil {
		http.Error(w, "保存配置失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// AdminDeleteWebhook 删除 webhook
func (h *Handler) AdminDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/admin/webhooks/")
	if name == "" {
		http.Error(w, "name 不能为空", http.StatusBadRequest)
		return
	}

	h.ConfigMu.Lock()
	defer h.ConfigMu.Unlock()
	if _, exists := h.Config.Webhooks[name]; !exists {
		http.Error(w, "未找到该 webhook", http.StatusNotFound)
		return
	}
	delete(h.Config.Webhooks, name)
	if err := config.SaveConfig(h.ConfigPath, h.Config); err != nil {
		http.Error(w, "保存配置失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// AdminListStats 列出统计
func (h *Handler) AdminListStats(w http.ResponseWriter, r *http.Request) {
	webhookName := r.URL.Query().Get("webhook_name")
	limit := 0
	stats := h.Stats.List(webhookName, limit)
	respondJSON(w, http.StatusOK, stats)
}

// AdminDeleteStat 删除单条统计
func (h *Handler) AdminDeleteStat(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "key 不能为空", http.StatusBadRequest)
		return
	}
	h.Stats.Delete(key)
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// AdminClearStats 清空统计
func (h *Handler) AdminClearStats(w http.ResponseWriter, r *http.Request) {
	h.Stats.Clear()
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// respondJSON 简化响应
func respondJSON(w http.ResponseWriter, code int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

// HandleGrafanaAlert 处理 Grafana 告警（保持向后兼容）
func (h *Handler) HandleGrafanaAlert(w http.ResponseWriter, r *http.Request) {
	h.HandleAlert(w, r)
}

// HandlePrometheusAlert 处理 Prometheus 告警（保持向后兼容）
func (h *Handler) HandlePrometheusAlert(w http.ResponseWriter, r *http.Request) {
	h.HandleAlert(w, r)
}

// HealthCheck 健康检查端点
func (h *Handler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
	})
}

// ServeAdmin Serve admin HTML page
func (h *Handler) ServeAdmin(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(h.StaticFS, "static/admin.html")
	if err != nil {
		http.Error(w, "未找到管理后台页面", http.StatusNotFound)
		log.Printf("Error serving admin UI: %v", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// AdminListSilences 列出静默规则
func (h *Handler) AdminListSilences(w http.ResponseWriter, r *http.Request) {
	silences := h.Silences.List()
	respondJSON(w, http.StatusOK, silences)
}

// AdminCreateSilence 创建静默规则
func (h *Handler) AdminCreateSilence(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WebhookName string `json:"webhookName"`
		Fingerprint string `json:"fingerprint"`
		Duration    string `json:"duration"` // e.g. "1h", "30m"
		Comment     string `json:"comment"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "无效的 JSON", http.StatusBadRequest)
		return
	}

	// 解析 duration
	d, err := time.ParseDuration(req.Duration)
	if err != nil {
		http.Error(w, "无效的时间格式: "+err.Error(), http.StatusBadRequest)
		return
	}

	entry := store.SilenceEntry{
		WebhookName: req.WebhookName,
		Fingerprint: req.Fingerprint,
		StartAt:     time.Now(),
		EndAt:       time.Now().Add(d),
		Comment:     req.Comment,
	}

	id := h.Silences.Add(entry)
	respondJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"id":     id,
	})
}

// AdminDeleteSilence 删除静默规则
func (h *Handler) AdminDeleteSilence(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/admin/silences/")
	if id == "" {
		http.Error(w, "id 不能为空", http.StatusBadRequest)
		return
	}
	h.Silences.Delete(id)
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
