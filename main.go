package main

import (
	"embed"
	"flag"
	"fmt"
	"lark-alert/config"
	"lark-alert/handler"
	"lark-alert/store"
	"log"
	"net/http"
)

//go:embed static
var staticFS embed.FS

func main() {
	configPath := flag.String("config", "config.json", "配置文件路径")
	flag.Parse()

	// 加载配置
	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 初始化数据库
	dbPath := "alert.db"
	db, err := store.InitDB(dbPath)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer db.Close()

	// 统计存储
	statsStore := store.NewStatsStore(db)
	// 静默存储
	silenceStore := store.NewSilenceStore(db)

	// 创建处理器
	h := handler.NewHandler(cfg, *configPath, cfg.Admin.Token, statsStore, silenceStore, staticFS)

	// 设置路由
	http.HandleFunc("/health", h.HealthCheck)
	http.HandleFunc("/webhook", h.HandleAlert)                      // 统一端点，自动识别来源
	http.HandleFunc("/webhook/grafana", h.HandleGrafanaAlert)       // 向后兼容
	http.HandleFunc("/webhook/prometheus", h.HandlePrometheusAlert) // 向后兼容

	// Admin 路由
	// Admin 路由
	http.HandleFunc("/admin", h.ServeAdmin)

	http.HandleFunc("/api/admin/webhooks", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.AdminListWebhooks(w, r)
		case http.MethodPost:
			h.AdminCreateWebhook(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	http.HandleFunc("/api/admin/webhooks/", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			h.AdminUpdateWebhook(w, r)
		case http.MethodDelete:
			h.AdminDeleteWebhook(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	http.HandleFunc("/admin/stats", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.AdminListStats(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	http.HandleFunc("/admin/stats/clear", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.AdminClearStats(w, r)
	}))
	// Silence API
	http.HandleFunc("/api/admin/silences", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.AdminListSilences(w, r)
		} else if r.Method == http.MethodPost {
			h.AdminCreateSilence(w, r)
		} else {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	http.HandleFunc("/api/admin/silences/", h.AdminAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			h.AdminDeleteSilence(w, r)
		} else {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))

	// 启动服务器
	addr := cfg.Server.Host
	if cfg.Server.Port > 0 {
		addr = fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	}

	log.Printf("服务器启动在 %s", addr)
	log.Printf("统一告警端点（自动识别）: http://%s/webhook", addr)
	log.Printf("Grafana 告警端点（向后兼容）: http://%s/webhook/grafana", addr)
	log.Printf("Prometheus 告警端点（向后兼容）: http://%s/webhook/prometheus", addr)
	log.Printf("管理后台: http://%s/admin", addr)

	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatalf("服务器启动失败: %v", err)
	}
}
