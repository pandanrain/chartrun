package notifier

import (
	"context"
	"io"
	"net/http"
	"net/smtp"
	"strings"
	"testing"
)

type mockRT func(*http.Request) (*http.Response, error)

func (f mockRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSMTPSenderWithAttachments(t *testing.T) {
	var capturedBody string
	var capturedTo []string
	sender := &SMTPSender{
		Cfg: SMTPConfig{
			Host: "smtp.local",
			Port: "587",
			From: "reports@chartrun.local",
			To:   []string{"ops@chartrun.local"},
		},
		SendFunc: func(_ string, _ smtp.Auth, _ string, to []string, msg []byte) error {
			capturedTo = to
			capturedBody = string(msg)
			return nil
		},
	}

	err := sender.Send(context.Background(), Message{
		Title:      "Daily Channel ROI",
		Summary:    "Executed 1 panel",
		RowCount:   42,
		DurationMs: 120,
		ImageBytes: []byte("PNGDATA"),
		PDFBytes:   []byte("PDFDATA"),
	})
	if err != nil {
		t.Fatalf("SMTPSender.Send failed: %v", err)
	}
	if len(capturedTo) != 1 || capturedTo[0] != "ops@chartrun.local" {
		t.Fatalf("unexpected recipients: %v", capturedTo)
	}
	if !strings.Contains(capturedBody, "image/png") || !strings.Contains(capturedBody, "application/pdf") {
		t.Fatalf("expected PNG and PDF MIME attachments in email body")
	}
}

func TestUploadFeishuImage(t *testing.T) {
	client := &http.Client{
		Transport: mockRT(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Path, "tenant_access_token") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"code":0,"tenant_access_token":"t-123"}`)),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":0,"data":{"image_key":"img_v2_abc"}}`)),
			}, nil
		}),
	}

	key, err := UploadFeishuImage(context.Background(), client, "app1", "sec1", []byte("PNG"))
	if err != nil {
		t.Fatalf("UploadFeishuImage failed: %v", err)
	}
	if key != "img_v2_abc" {
		t.Fatalf("unexpected image_key %q", key)
	}
}

func TestUploadSlackFile(t *testing.T) {
	steps := 0
	client := &http.Client{
		Transport: mockRT(func(req *http.Request) (*http.Response, error) {
			steps++
			switch {
			case strings.Contains(req.URL.Path, "getUploadURLExternal"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"ok":true,"upload_url":"/upload/f1","file_id":"F123"}`)),
				}, nil
			case strings.Contains(req.URL.Path, "completeUploadExternal"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`ok`)),
				}, nil
			}
		}),
	}

	if err := UploadSlackFile(context.Background(), client, "xoxb-test", "C01", "roi.png", []byte("PNG"), "Daily ROI"); err != nil {
		t.Fatalf("UploadSlackFile failed: %v", err)
	}
	if steps != 3 {
		t.Fatalf("expected 3 upload steps, got %d", steps)
	}
}
