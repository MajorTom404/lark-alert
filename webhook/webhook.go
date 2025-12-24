package webhook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"lark-alert/models"
	"net/http"
	"strings"
	"text/template"
	"time"
)

// Client Webhook 客户端
type Client struct {
	HTTPClient *http.Client
	Headers    map[string]string
}

// NewClient 创建新的 Webhook 客户端
func NewClient(headers map[string]string) *Client {
	return &Client{
		HTTPClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		Headers: headers,
	}
}

// LarkMessage 飞书/Lark 消息格式
type LarkMessage struct {
	MsgType string       `json:"msg_type"`
	Content *LarkContent `json:"content,omitempty"`
	Card    *LarkCard    `json:"card,omitempty"`
}

// LarkContent 飞书消息内容
type LarkContent struct {
	Text string `json:"text,omitempty"`
}

// LarkCard 飞书卡片格式
type LarkCard struct {
	Header   *LarkCardHeader   `json:"header,omitempty"`
	Elements []LarkCardElement `json:"elements"`
	Config   *LarkCardConfig   `json:"config,omitempty"`
}

// LarkCardHeader 卡片标题
type LarkCardHeader struct {
	Title    *LarkCardText `json:"title,omitempty"`
	Template string        `json:"template,omitempty"` // 标题颜色: blue, wathet, turquoise, green, yellow, orange, red, carmine, violet, purple, indigo, grey
}

// LarkCardElement 卡片元素
type LarkCardElement struct {
	Tag      string            `json:"tag"`
	Content  string            `json:"content,omitempty"`
	Elements []LarkCardElement `json:"elements,omitempty"` // 用于 note 元素
}

// LarkCardText 卡片文本
type LarkCardText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

// LarkCardConfig 卡片配置
type LarkCardConfig struct {
	WideScreenMode bool `json:"wide_screen_mode"`
	EnableForward  bool `json:"enable_forward"`
}

// SendAlert 发送告警到 webhook
func (c *Client) SendAlert(webhookURL string, alert models.UnifiedAlert, customTemplate string) error {
	message := c.buildLarkMessage(alert, customTemplate)

	jsonData, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("序列化消息失败: %w", err)
	}

	req, err := http.NewRequest("POST", webhookURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("发送请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("webhook 返回错误状态码 %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// buildLarkMessage 构建飞书消息卡片
func (c *Client) buildLarkMessage(alert models.UnifiedAlert, customTemplate string) *LarkMessage {
	// 默认模板颜色和图标
	templateColor := "grey"
	statusEmoji := "🔔"

	switch alert.Status {
	case "resolved", "ok":
		templateColor = "turquoise" // 苹果风格的青色/绿色
		statusEmoji = "✅"
	case "firing":
		templateColor = "carmine" // 更深沉的警告红
		statusEmoji = "🚨"
	}

	title := alert.Title
	if title == "" {
		title = "告警通知"
	}

	var elements []LarkCardElement

	if customTemplate != "" {
		// 使用自定义模板
		tmpl, err := template.New("lark").Parse(customTemplate)
		if err != nil {
			// 如果解析失败，回退到错误提示
			elements = []LarkCardElement{
				{
					Tag:     "markdown",
					Content: fmt.Sprintf("❌ **模板解析错误**: %v\n\n```\n%s\n```", err, customTemplate),
				},
			}
		} else {
			var tpl bytes.Buffer
			if err := tmpl.Execute(&tpl, alert); err != nil {
				// 如果执行失败，回退到错误提示
				elements = []LarkCardElement{
					{
						Tag:     "markdown",
						Content: fmt.Sprintf("❌ **模板执行错误**: %v", err),
					},
				}
			} else {
				elements = []LarkCardElement{
					{
						Tag:     "markdown",
						Content: tpl.String(),
					},
				}
			}
		}
	} else {
		// 构建默认 Markdown 内容
		var mdText bytes.Buffer

		if alert.Severity != "" {
			mdText.WriteString(fmt.Sprintf("⚡ **级别**: %s\n", alert.Severity))
		}

		if alert.Message != "" {
			mdText.WriteString(fmt.Sprintf("📝 **描述**: %s\n", alert.Message))
		}

		// 添加标签信息
		if len(alert.Labels) > 0 {
			mdText.WriteString("\n🏷️ **标签细节**:\n")
			for k, v := range alert.Labels {
				mdText.WriteString(fmt.Sprintf("- `%s`: %s\n", k, v))
			}
		}

		elements = []LarkCardElement{
			{
				Tag:     "markdown",
				Content: mdText.String(),
			},
			{
				Tag: "hr",
			},
		}

		// 添加备注信息（来源和时间）
		var noteParts []string
		noteParts = append(noteParts, fmt.Sprintf("🔗 %s", alert.Source))
		if alert.StartsAt != "" {
			noteParts = append(noteParts, fmt.Sprintf("🕒 %s", alert.StartsAt))
		}

		elements = append(elements, LarkCardElement{
			Tag: "note",
			Elements: []LarkCardElement{
				{
					Tag:     "plain_text",
					Content: strings.Join(noteParts, "  |  "),
				},
			},
		})
	}

	return &LarkMessage{
		MsgType: "interactive",
		Card: &LarkCard{
			Header: &LarkCardHeader{
				Title: &LarkCardText{
					Tag:     "plain_text",
					Content: fmt.Sprintf("%s %s", statusEmoji, title),
				},
				Template: templateColor,
			},
			Elements: elements,
			Config: &LarkCardConfig{
				WideScreenMode: true,
				EnableForward:  true,
			},
		},
	}
}
