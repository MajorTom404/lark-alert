package parser

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"lark-alert/models"
)

// DetectAndParse 自动检测告警格式并解析
func DetectAndParse(data []byte) ([]models.UnifiedAlert, string, error) {
	// 先尝试解析为 Grafana 格式
	alerts, err := ParseGrafanaAlert(data)
	if err == nil && len(alerts) > 0 {
		return alerts, "grafana", nil
	}

	// 再尝试解析为 Prometheus 格式
	alerts, err = ParsePrometheusAlert(data)
	if err == nil && len(alerts) > 0 {
		return alerts, "prometheus", nil
	}

	return nil, "", fmt.Errorf("无法识别告警格式，既不是 Grafana 也不是 Prometheus")
}

// ParseGrafanaAlert 解析 Grafana 告警格式
func ParseGrafanaAlert(data []byte) ([]models.UnifiedAlert, error) {
	var grafanaAlert models.GrafanaAlert
	if err := json.Unmarshal(data, &grafanaAlert); err != nil {
		return nil, fmt.Errorf("解析 Grafana 告警失败: %w", err)
	}

	var unifiedAlerts []models.UnifiedAlert
	for _, alert := range grafanaAlert.Alerts {
		unified := models.UnifiedAlert{
			Status:      alert.Status,
			Labels:      alert.Labels,
			Annotations: alert.Annotations,
			StartsAt:    alert.StartsAt,
			EndsAt:      alert.EndsAt,
			Source:      "grafana",
			Fingerprint: alert.Fingerprint,
		}
		
		// 如果没有 fingerprint，使用 labels 生成唯一标识
		if unified.Fingerprint == "" {
			unified.Fingerprint = generateFingerprint(alert.Labels)
		}

		// 从 annotations 中提取标题和消息
		if title, ok := alert.Annotations["summary"]; ok {
			unified.Title = title
		} else if title, ok := alert.Annotations["title"]; ok {
			unified.Title = title
		} else {
			unified.Title = "Grafana 告警"
		}

		if message, ok := alert.Annotations["description"]; ok {
			unified.Message = message
		} else if message, ok := alert.Annotations["message"]; ok {
			unified.Message = message
		}

		// 从 labels 中提取严重程度
		if severity, ok := alert.Labels["severity"]; ok {
			unified.Severity = severity
		} else if severity, ok := alert.Labels["alertname"]; ok {
			unified.Severity = severity
		}

		unifiedAlerts = append(unifiedAlerts, unified)
	}

	return unifiedAlerts, nil
}

// ParsePrometheusAlert 解析 Prometheus 告警格式
func ParsePrometheusAlert(data []byte) ([]models.UnifiedAlert, error) {
	var prometheusAlert models.PrometheusAlert
	if err := json.Unmarshal(data, &prometheusAlert); err != nil {
		return nil, fmt.Errorf("解析 Prometheus 告警失败: %w", err)
	}

	var unifiedAlerts []models.UnifiedAlert
	for _, alert := range prometheusAlert.Alerts {
		unified := models.UnifiedAlert{
			Status:   alert.Status,
			StartsAt: alert.StartsAt,
			EndsAt:   alert.EndsAt,
			Source:   "prometheus",
			Fingerprint: alert.Fingerprint,
		}
		
		// 如果没有 fingerprint，使用 labels 生成唯一标识
		if unified.Fingerprint == "" {
			labelsStr := make(map[string]string)
			for k, v := range alert.Labels {
				labelsStr[k] = fmt.Sprintf("%v", v)
			}
			unified.Fingerprint = generateFingerprint(labelsStr)
		}

		// 转换 labels
		unified.Labels = make(map[string]string)
		for k, v := range alert.Labels {
			unified.Labels[k] = fmt.Sprintf("%v", v)
		}

		// 转换 annotations
		unified.Annotations = make(map[string]string)
		for k, v := range alert.Annotations {
			unified.Annotations[k] = fmt.Sprintf("%v", v)
		}

		// 从 annotations 中提取标题和消息
		if title, ok := alert.Annotations["summary"]; ok {
			unified.Title = fmt.Sprintf("%v", title)
		} else if title, ok := alert.Annotations["title"]; ok {
			unified.Title = fmt.Sprintf("%v", title)
		} else {
			unified.Title = "Prometheus 告警"
		}

		if message, ok := alert.Annotations["description"]; ok {
			unified.Message = fmt.Sprintf("%v", message)
		} else if message, ok := alert.Annotations["message"]; ok {
			unified.Message = fmt.Sprintf("%v", message)
		}

		// 从 labels 中提取严重程度
		if severity, ok := alert.Labels["severity"]; ok {
			unified.Severity = fmt.Sprintf("%v", severity)
		} else if alertname, ok := alert.Labels["alertname"]; ok {
			unified.Severity = fmt.Sprintf("%v", alertname)
		}

		unifiedAlerts = append(unifiedAlerts, unified)
	}

	return unifiedAlerts, nil
}

// generateFingerprint 根据 labels 生成唯一标识
func generateFingerprint(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	
	// 对 keys 排序以确保一致性
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	
	// 构建字符串
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, labels[k]))
	}
	
	// 生成 MD5 hash
	hash := md5.Sum([]byte(strings.Join(parts, "|")))
	return fmt.Sprintf("%x", hash)
}

