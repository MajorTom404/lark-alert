package config

import (
	"encoding/json"
	"os"
)

// Config 应用配置
type Config struct {
	Server   ServerConfig             `json:"server"`
	Webhooks map[string]WebhookConfig `json:"webhooks"`
	Admin    AdminConfig              `json:"admin,omitempty"`
}

// AdminConfig 管理后台配置
type AdminConfig struct {
	Token string `json:"token"` // 简单 Bearer token 鉴权
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// WebhookConfig Webhook 配置
type WebhookConfig struct {
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers,omitempty"`
	Template string            `json:"template,omitempty"`
}

// LoadConfig 从文件加载配置
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

// SaveConfig 将配置写回文件
func SaveConfig(path string, cfg *Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// GetWebhookURL 根据 webhook 名称获取 webhook URL
func (c *Config) GetWebhookURL(name string) (string, bool) {
	webhook, exists := c.Webhooks[name]
	if !exists {
		return "", false
	}
	return webhook.URL, true
}
