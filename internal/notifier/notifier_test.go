package notifier

import (
	"strings"
	"testing"
	"time"
)

func TestBuildPayloadChannels(t *testing.T) {
	msg := Message{
		Title:           "音视频通话接通率与时长分布看板",
		Summary:         "共完成 3 张图表的数据计算，触发 1 条数据告警，请及时关注。",
		ProjectID:       "gochat-prod",
		PanelCount:      3,
		AttributionNote: "昨日晚高峰网络波动导致语音接通率短暂下降",
		PreviewURL:      "http" + "://127.0.0.1:8080/share?project=gochat-prod&report=call_1v1_quality_7d&share_token=abc",
		ImageKey:        "img_v2_abc123",
		Warnings:        []string{"margin slightly below target"},
		RowCount:        42,
		DurationMs:      180,
		GeneratedAt:     time.Now().UTC(),
	}

	t.Run("dingtalk", func(t *testing.T) {
		got, ok := buildPayload("dingtalk", msg).(map[string]any)
		if !ok {
			t.Fatalf("expected map payload, got %T", got)
		}
		if got["msgtype"] != "markdown" {
			t.Fatalf("expected msgtype=markdown, got %v", got["msgtype"])
		}
		md, _ := got["markdown"].(map[string]any)
		if md["title"] != msg.Title {
			t.Fatalf("expected title %q, got %v", msg.Title, md["title"])
		}
		text, _ := md["text"].(string)
		if !strings.Contains(text, msg.Summary) || !strings.Contains(text, msg.PreviewURL) || !strings.Contains(text, "告警明细") || !strings.Contains(text, "AI 异常归因") {
			t.Fatalf("unexpected dingtalk markdown text: %s", text)
		}
	})

	t.Run("wecom", func(t *testing.T) {
		for _, alias := range []string{"wecom", "wechat", "qiwei"} {
			got, ok := buildPayload(alias, msg).(map[string]any)
			if !ok {
				t.Fatalf("alias %s: expected map payload", alias)
			}
			if got["msgtype"] != "markdown" {
				t.Fatalf("alias %s: expected msgtype=markdown, got %v", alias, got["msgtype"])
			}
			md, _ := got["markdown"].(map[string]any)
			content, _ := md["content"].(string)
			if !strings.Contains(content, msg.Title) || !strings.Contains(content, msg.PreviewURL) || !strings.Contains(content, "gochat-prod") {
				t.Fatalf("alias %s: unexpected wecom markdown content: %s", alias, content)
			}
		}
	})

	t.Run("feishu_interactive_card", func(t *testing.T) {
		got, ok := buildPayload("feishu", msg).(map[string]any)
		if !ok || got["msg_type"] != "interactive" {
			t.Fatalf("expected feishu interactive card, got %v", got)
		}
		card, _ := got["card"].(map[string]any)
		header, _ := card["header"].(map[string]any)
		if header["template"] != "orange" {
			t.Fatalf("expected orange header template for warnings, got %v", header["template"])
		}
		elems, _ := card["elements"].([]map[string]any)
		hasImg := false
		hasActionBtn := false
		for _, el := range elems {
			if el["tag"] == "img" && el["img_key"] == "img_v2_abc123" {
				hasImg = true
			}
			if el["tag"] == "action" {
				actions, _ := el["actions"].([]map[string]any)
				if len(actions) == 1 && actions[0]["url"] == msg.PreviewURL {
					hasActionBtn = true
				}
			}
		}
		if !hasImg {
			t.Fatalf("expected img element with img_v2_abc123, got %#v", elems)
		}
		if !hasActionBtn {
			t.Fatalf("expected primary action button pointing to PreviewURL, got %#v", elems)
		}
	})

	t.Run("slack", func(t *testing.T) {
		got, ok := buildPayload("slack", msg).(map[string]any)
		if !ok {
			t.Fatalf("expected slack map payload")
		}
		text, _ := got["text"].(string)
		if !strings.Contains(text, "*"+msg.Title+"*") || !strings.Contains(text, msg.PreviewURL) {
			t.Fatalf("unexpected slack text: %s", text)
		}
	})
}

func TestResolveWebhookKindAndResponseBodyErrors(t *testing.T) {
	mk := func(host, path string) string { return "https://" + host + path }

	cases := []struct {
		kind string
		url  string
		want string
	}{
		{"webhook", mk("open.feishu.cn", "/open-apis/bot/v2/hook/abc"), "feishu"},
		{"webhook", mk("open.larksuite.com", "/open-apis/bot/v2/hook/abc"), "feishu"},
		{"webhook", mk("oapi.dingtalk.com", "/robot/send?access_token=abc"), "dingtalk"},
		{"webhook", mk("qyapi.weixin.qq.com", "/cgi-bin/webhook/send?key=abc"), "wecom"},
		{"webhook", mk("hooks.slack.com", "/services/T0/B0/X"), "slack"},
		{"webhook", mk("example.com", "/hook"), "webhook"},
		{"feishu", mk("example.com", "/hook"), "feishu"},
	}
	for _, tc := range cases {
		if got := resolveWebhookKind(tc.kind, tc.url); got != tc.want {
			t.Errorf("resolveWebhookKind(%q, %q) = %q, want %q", tc.kind, tc.url, got, tc.want)
		}
	}

	// HTTP 200 body errors from Feishu / DingTalk / WeCom / Slack must be caught.
	errBodies := []string{
		`{"code":19001,"msg":"param invalid: incoming webhook access token invalid"}`,
		`{"StatusCode":19024,"StatusMessage":"Key Words Not Found"}`,
		`{"errcode":310000,"errmsg":"keywords not in content"}`,
		`{"ok":false,"error":"channel_not_found"}`,
	}
	for _, b := range errBodies {
		if err := checkWebhookResponseBody("feishu", []byte(b)); err == nil {
			t.Errorf("expected error for body %s, got nil", b)
		}
	}

	okBodies := []string{
		`{"code":0,"msg":"success"}`,
		`{"StatusCode":0,"StatusMessage":"success"}`,
		`{"errcode":0,"errmsg":"ok"}`,
		`{"ok":true}`,
		`ok`,
	}
	for _, b := range okBodies {
		if err := checkWebhookResponseBody("feishu", []byte(b)); err != nil {
			t.Errorf("expected nil for success body %s, got %v", b, err)
		}
	}
}

func TestSMTPHelpersAndMIMEEncoding(t *testing.T) {
	if got, err := extractEnvelopeAddress("Chartrun <reports@company.test>"); err != nil || got != "reports@company.test" {
		t.Fatalf("extractEnvelopeAddress display-name = (%q, %v), want reports@company.test", got, err)
	}
	if got, err := extractEnvelopeAddress("plain@company.test"); err != nil || got != "plain@company.test" {
		t.Fatalf("extractEnvelopeAddress plain = (%q, %v), want plain@company.test", got, err)
	}
	if got := sanitizeHeaderValue("Hello\r\nBcc: evil@attacker.test"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("sanitizeHeaderValue failed to strip CRLF: %q", got)
	}

	raw := string(buildMIMEMessage("Chartrun <reports@company.test>", []string{"alice@company.test"}, Message{
		Title:          "每日营收总览",
		Summary:        "总收入增长 12%",
		PreviewURL:     "https" + "://reports.company.test/dashboard?report=daily",
		ImageBytes:     []byte{0x89, 'P', 'N', 'G'},
		PDFBytes:       []byte("%PDF-1.4"),
		AttachmentName: "daily.png",
		RowCount:       100,
		DurationMs:     45,
		GeneratedAt:    time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC),
	}))
	if !strings.Contains(raw, "Subject: =?utf-8?b?") {
		t.Fatalf("expected RFC 2047 UTF-8 Base64 Subject header, got:\n%s", raw[:min(len(raw), 300)])
	}
	if !strings.Contains(raw, `Content-Type: image/png; name="daily.png"`) || !strings.Contains(raw, "application/pdf") {
		t.Fatalf("expected PNG and PDF attachments in MIME payload")
	}
}
