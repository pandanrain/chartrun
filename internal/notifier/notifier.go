package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Message represents a deterministic report notification payload.
type Message struct {
	Title           string    `json:"title"`
	Summary         string    `json:"summary"`
	ProjectID       string    `json:"project_id,omitempty"`
	PanelCount      int       `json:"panel_count,omitempty"`
	FailedPanels    int       `json:"failed_panels,omitempty"`
	AttributionNote string    `json:"attribution_note,omitempty"`
	ActionText      string    `json:"action_text,omitempty"`
	PreviewURL      string    `json:"preview_url,omitempty"`
	ImageURL        string    `json:"image_url,omitempty"`
	ImageKey        string    `json:"image_key,omitempty"` // Uploaded platform image key (e.g. Feishu img_key)
	ImageBytes      []byte    `json:"-"`                   // Optional rendered PNG bytes
	PDFBytes        []byte    `json:"-"`                   // Optional rendered PDF bytes
	AttachmentName  string    `json:"-"`
	Warnings        []string  `json:"warnings,omitempty"`
	RowCount        int64     `json:"row_count"`
	DurationMs      int64     `json:"duration_ms"`
	GeneratedAt     time.Time `json:"generated_at"`
}

// Sender dispatches a Message to an external channel (Webhook, Slack, Feishu, Email).
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// WebhookSender posts structured JSON payloads to generic Webhook, Slack, or Feishu endpoints.
type WebhookSender struct {
	Kind   string // "webhook", "slack", "feishu", "dingtalk", "wecom"
	URL    string
	Client *http.Client
}

// resolveWebhookKind infers known IM bot platforms from the webhook host when Kind is generic ("webhook" or empty)
// so pasting a Feishu/DingTalk/WeCom/Slack bot URL into the free Webhook channel formats a valid message payload.
func resolveWebhookKind(kind, rawURL string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k != "" && k != "webhook" {
		return k
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return k
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "open.feishu.cn" || strings.HasSuffix(host, ".feishu.cn") ||
		host == "open.larksuite.com" || strings.HasSuffix(host, ".larksuite.com"):
		return "feishu"
	case host == "oapi.dingtalk.com" || strings.HasSuffix(host, ".dingtalk.com"):
		return "dingtalk"
	case host == "qyapi.weixin.qq.com":
		return "wecom"
	case host == "hooks.slack.com":
		return "slack"
	default:
		return k
	}
}

// checkWebhookResponseBody detects application-level errors returned inside HTTP 200 JSON responses
// by Feishu (code / StatusCode), DingTalk & WeCom (errcode), and Slack (ok=false).
func checkWebhookResponseBody(kind string, body []byte) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var res struct {
		Code          *int   `json:"code"`
		Msg           string `json:"msg"`
		StatusCode    *int   `json:"StatusCode"`
		StatusMessage string `json:"StatusMessage"`
		ErrCode       *int   `json:"errcode"`
		ErrMsg        string `json:"errmsg"`
		OK            *bool  `json:"ok"`
		Error         string `json:"error"`
	}
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return nil
	}
	if res.Code != nil && *res.Code != 0 {
		return fmt.Errorf("%s rejected message (code=%d: %s)", kind, *res.Code, strings.TrimSpace(res.Msg))
	}
	if res.StatusCode != nil && *res.StatusCode != 0 {
		return fmt.Errorf("%s rejected message (StatusCode=%d: %s)", kind, *res.StatusCode, strings.TrimSpace(res.StatusMessage))
	}
	if res.ErrCode != nil && *res.ErrCode != 0 {
		return fmt.Errorf("%s rejected message (errcode=%d: %s)", kind, *res.ErrCode, strings.TrimSpace(res.ErrMsg))
	}
	if res.OK != nil && !*res.OK {
		return fmt.Errorf("%s rejected message (%s)", kind, strings.TrimSpace(res.Error))
	}
	return nil
}

// Send formats and posts msg to the configured endpoint.
func (s *WebhookSender) Send(ctx context.Context, msg Message) error {
	if strings.TrimSpace(s.URL) == "" {
		return fmt.Errorf("notifier webhook url is empty")
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	effectiveKind := resolveWebhookKind(s.Kind, s.URL)
	payload := buildPayload(effectiveKind, msg)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post %s notification: %w", effectiveKind, err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(respBody))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		if snippet != "" {
			return fmt.Errorf("%s notification returned HTTP %d: %s", effectiveKind, resp.StatusCode, snippet)
		}
		return fmt.Errorf("%s notification returned HTTP %d", effectiveKind, resp.StatusCode)
	}
	if err := checkWebhookResponseBody(effectiveKind, respBody); err != nil {
		return err
	}
	return nil
}

func formatDurationLabel(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.2fs", float64(ms)/1000.0)
}

func formatGeneratedAt(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func resolveActionText(msg Message) string {
	if s := strings.TrimSpace(msg.ActionText); s != "" {
		return s
	}
	return "查看完整看板"
}

func formatWarningsList(warnings []string, maxItems int) string {
	if len(warnings) == 0 {
		return ""
	}
	limit := len(warnings)
	if maxItems > 0 && limit > maxItems {
		limit = maxItems
	}
	lines := make([]string, 0, limit+1)
	for i := 0; i < limit; i++ {
		lines = append(lines, "• "+strings.TrimSpace(warnings[i]))
	}
	if len(warnings) > limit {
		lines = append(lines, fmt.Sprintf("• …其余 %d 条告警请前往看板查看", len(warnings)-limit))
	}
	return strings.Join(lines, "\n")
}

func buildPayload(kind string, msg Message) any {
	actionText := resolveActionText(msg)
	genTime := formatGeneratedAt(msg.GeneratedAt)
	durLabel := formatDurationLabel(msg.DurationMs)
	warnBullets := formatWarningsList(msg.Warnings, 5)
	attrNote := strings.TrimSpace(msg.AttributionNote)

	statusText := "正常"
	statusEmoji := "✅"
	feishuTemplate := "blue"
	wecomStatus := `<font color="info">正常</font>`
	if msg.FailedPanels > 0 {
		statusText = fmt.Sprintf("异常（%d 张图表失败）", msg.FailedPanels)
		statusEmoji = "❌"
		feishuTemplate = "red"
		wecomStatus = fmt.Sprintf(`<font color="warning">%s</font>`, statusText)
	} else if len(msg.Warnings) > 0 {
		statusText = fmt.Sprintf("告警（%d 条）", len(msg.Warnings))
		statusEmoji = "⚠️"
		feishuTemplate = "orange"
		wecomStatus = fmt.Sprintf(`<font color="warning">%s</font>`, statusText)
	}

	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "slack":
		var parts []string
		parts = append(parts, fmt.Sprintf("*%s*", msg.Title))
		if strings.TrimSpace(msg.Summary) != "" {
			parts = append(parts, msg.Summary)
		}
		meta := []string{fmt.Sprintf("%s %s", statusEmoji, statusText)}
		if msg.ProjectID != "" {
			meta = append(meta, "项目: `"+msg.ProjectID+"`")
		}
		if msg.PanelCount > 0 {
			meta = append(meta, fmt.Sprintf("图表: %d 张", msg.PanelCount))
		}
		if msg.RowCount > 0 || msg.DurationMs > 0 {
			meta = append(meta, fmt.Sprintf("数据: %d 行 · 耗时: %s", msg.RowCount, durLabel))
		}
		if genTime != "" {
			meta = append(meta, "时间: "+genTime)
		}
		parts = append(parts, strings.Join(meta, "  |  "))
		if warnBullets != "" {
			parts = append(parts, "*告警明细*\n"+warnBullets)
		}
		if attrNote != "" {
			parts = append(parts, "*AI 异常归因*\n"+attrNote)
		}
		if msg.PreviewURL != "" {
			parts = append(parts, fmt.Sprintf("<%s|%s →>", msg.PreviewURL, actionText))
		}
		return map[string]any{"text": strings.Join(parts, "\n\n")}

	case "feishu", "lark":
		elements := make([]map[string]any, 0, 8)
		if strings.TrimSpace(msg.Summary) != "" {
			elements = append(elements, map[string]any{
				"tag":  "div",
				"text": map[string]any{"tag": "lark_md", "content": msg.Summary},
			})
		}

		// Structured 2-column metric grid
		fields := make([]map[string]any, 0, 6)
		addField := func(label, val string) {
			fields = append(fields, map[string]any{
				"is_short": true,
				"text": map[string]any{
					"tag":     "lark_md",
					"content": fmt.Sprintf("**%s**\n%s", label, val),
				},
			})
		}
		if msg.ProjectID != "" {
			addField("所属项目", msg.ProjectID)
		}
		addField("执行状态", fmt.Sprintf("%s %s", statusEmoji, statusText))
		if msg.PanelCount > 0 {
			addField("包含图表", fmt.Sprintf("%d 张", msg.PanelCount))
		}
		if msg.RowCount > 0 || msg.DurationMs > 0 {
			addField("数据 / 耗时", fmt.Sprintf("%d 行 · %s", msg.RowCount, durLabel))
		}
		if genTime != "" {
			addField("生成时间", genTime)
		}
		if len(fields) > 0 {
			elements = append(elements, map[string]any{
				"tag":    "div",
				"fields": fields,
			})
		}

		if msg.ImageKey != "" {
			elements = append(elements, map[string]any{
				"tag":     "img",
				"img_key": msg.ImageKey,
				"alt":     map[string]any{"tag": "plain_text", "content": msg.Title},
			})
		}

		if warnBullets != "" {
			elements = append(elements,
				map[string]any{"tag": "hr"},
				map[string]any{
					"tag": "div",
					"text": map[string]any{
						"tag":     "lark_md",
						"content": fmt.Sprintf("⚠️ **数据告警明细**\n%s", warnBullets),
					},
				},
			)
		}

		if attrNote != "" {
			elements = append(elements,
				map[string]any{"tag": "hr"},
				map[string]any{
					"tag": "div",
					"text": map[string]any{
						"tag":     "lark_md",
						"content": fmt.Sprintf("🤖 **AI 异常归因**\n%s", attrNote),
					},
				},
			)
		}

		if msg.PreviewURL != "" {
			elements = append(elements, map[string]any{
				"tag": "action",
				"actions": []map[string]any{
					{
						"tag":  "button",
						"type": "primary",
						"text": map[string]any{
							"tag":     "plain_text",
							"content": actionText,
						},
						"url": msg.PreviewURL,
					},
				},
			})
		}

		footerText := "Chartrun 数据报表推送"
		if strings.Contains(msg.PreviewURL, "/share?") {
			footerText = "Chartrun · 点击按钮免登录直达只读看板（支持手机端查看）"
		}
		elements = append(elements, map[string]any{
			"tag": "note",
			"elements": []map[string]any{
				{"tag": "plain_text", "content": footerText},
			},
		})

		header := map[string]any{
			"template": feishuTemplate,
			"title":    map[string]any{"tag": "plain_text", "content": msg.Title},
		}
		if msg.ProjectID != "" {
			header["subtitle"] = map[string]any{"tag": "plain_text", "content": "项目 · " + msg.ProjectID}
		}

		return map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"config": map[string]any{
					"wide_screen_mode": true,
				},
				"header":   header,
				"elements": elements,
			},
		}

	case "dingtalk":
		var lines []string
		lines = append(lines, fmt.Sprintf("### %s %s", statusEmoji, msg.Title))
		if strings.TrimSpace(msg.Summary) != "" {
			lines = append(lines, msg.Summary)
		}
		var meta []string
		if msg.ProjectID != "" {
			meta = append(meta, fmt.Sprintf("- **项目**：%s", msg.ProjectID))
		}
		meta = append(meta, fmt.Sprintf("- **状态**：%s", statusText))
		if msg.PanelCount > 0 {
			meta = append(meta, fmt.Sprintf("- **图表**：%d 张", msg.PanelCount))
		}
		if msg.RowCount > 0 || msg.DurationMs > 0 {
			meta = append(meta, fmt.Sprintf("- **数据**：%d 行 · 耗时 %s", msg.RowCount, durLabel))
		}
		if genTime != "" {
			meta = append(meta, fmt.Sprintf("- **时间**：%s", genTime))
		}
		lines = append(lines, strings.Join(meta, "\n"))
		if warnBullets != "" {
			lines = append(lines, "**⚠️ 告警明细**\n\n"+warnBullets)
		}
		if attrNote != "" {
			lines = append(lines, "**🤖 AI 异常归因**\n\n"+attrNote)
		}
		if msg.ImageURL != "" && (strings.HasPrefix(msg.ImageURL, "http://") || strings.HasPrefix(msg.ImageURL, "https://")) {
			lines = append(lines, fmt.Sprintf("![preview](%s)", msg.ImageURL))
		}
		if msg.PreviewURL != "" {
			lines = append(lines, fmt.Sprintf("[%s →](%s)", actionText, msg.PreviewURL))
		}
		return map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": msg.Title,
				"text":  strings.Join(lines, "\n\n"),
			},
		}

	case "wecom", "wechat", "qiwei":
		var lines []string
		lines = append(lines, fmt.Sprintf("### %s", msg.Title))
		if strings.TrimSpace(msg.Summary) != "" {
			lines = append(lines, msg.Summary)
		}
		var meta []string
		if msg.ProjectID != "" {
			meta = append(meta, fmt.Sprintf("> 项目：<font color=\"comment\">%s</font>", msg.ProjectID))
		}
		meta = append(meta, fmt.Sprintf("> 状态：%s", wecomStatus))
		if msg.PanelCount > 0 {
			meta = append(meta, fmt.Sprintf("> 图表：<font color=\"comment\">%d 张</font>", msg.PanelCount))
		}
		if msg.RowCount > 0 || msg.DurationMs > 0 {
			meta = append(meta, fmt.Sprintf("> 数据：<font color=\"comment\">%d 行 · 耗时 %s</font>", msg.RowCount, durLabel))
		}
		if genTime != "" {
			meta = append(meta, fmt.Sprintf("> 时间：<font color=\"comment\">%s</font>", genTime))
		}
		lines = append(lines, strings.Join(meta, "\n"))
		if warnBullets != "" {
			lines = append(lines, "**告警明细**\n"+warnBullets)
		}
		if attrNote != "" {
			lines = append(lines, "**AI 异常归因**\n"+attrNote)
		}
		if msg.PreviewURL != "" {
			lines = append(lines, fmt.Sprintf("[%s →](%s)", actionText, msg.PreviewURL))
		}
		return map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"content": strings.Join(lines, "\n"),
			},
		}

	default:
		return msg
	}
}
