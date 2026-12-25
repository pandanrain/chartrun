package notifier

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/smtp"
	"os"
	"strings"
)

// SMTPConfig configures pure-stdlib SMTP email delivery for Pro reports.
type SMTPConfig struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
	To       []string
}

// SMTPSender sends multipart emails with optional PNG or PDF attachments.
type SMTPSender struct {
	Cfg      SMTPConfig
	SendFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error
}

// NewSMTPSenderFromEnv initializes an SMTPSender using CHARTRUN_SMTP_* environment variables.
func NewSMTPSenderFromEnv(recipients []string) *SMTPSender {
	port := strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_PORT"))
	if port == "" {
		port = "587"
	}
	from := strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_FROM"))
	if from == "" {
		from = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_USER"))
	}
	return &SMTPSender{
		Cfg: SMTPConfig{
			Host:     strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_HOST")),
			Port:     port,
			Username: strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_USER")),
			Password: strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_PASS")),
			From:     from,
			To:       recipients,
		},
	}
}

// Send formats a MIME multipart email (text body + optional PNG/PDF attachment) and sends it via SMTP.
func (s *SMTPSender) Send(_ context.Context, msg Message) error {
	if s.Cfg.Host == "" || s.Cfg.From == "" || len(s.Cfg.To) == 0 {
		return fmt.Errorf("smtp requires host, from, and at least one recipient")
	}
	raw := buildMIMEMessage(s.Cfg.From, s.Cfg.To, msg)
	addr := s.Cfg.Host + ":" + s.Cfg.Port
	var auth smtp.Auth
	if s.Cfg.Username != "" {
		auth = smtp.PlainAuth("", s.Cfg.Username, s.Cfg.Password, s.Cfg.Host)
	}
	sendFn := s.SendFunc
	if sendFn == nil {
		sendFn = smtp.SendMail
	}
	return sendFn(addr, auth, s.Cfg.From, s.Cfg.To, raw)
}

func buildMIMEMessage(from string, to []string, msg Message) []byte {
	boundary := "chartrun-boundary-8f92c1"
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", from)
	fmt.Fprintf(&buf, "To: %s\r\n", strings.Join(to, ", "))
	fmt.Fprintf(&buf, "Subject: [Chartrun] %s\r\n", msg.Title)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", boundary)

	// Text part
	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	fmt.Fprintf(&buf, "Content-Type: text/plain; charset=\"utf-8\"\r\n\r\n")
	fmt.Fprintf(&buf, "%s\n\nRows: %d | Duration: %dms\n", msg.Summary, msg.RowCount, msg.DurationMs)
	if len(msg.Warnings) > 0 {
		fmt.Fprintf(&buf, "\nWarnings:\n- %s\n", strings.Join(msg.Warnings, "\n- "))
	}
	if msg.PreviewURL != "" {
		fmt.Fprintf(&buf, "\nPreview: %s\n", msg.PreviewURL)
	}
	fmt.Fprintf(&buf, "\r\n")

	// Optional PNG attachment
	if len(msg.ImageBytes) > 0 {
		name := msg.AttachmentName
		if name == "" {
			name = "chart.png"
		}
		writeAttachment(&buf, boundary, "image/png", name, msg.ImageBytes)
	}
	// Optional PDF attachment
	if len(msg.PDFBytes) > 0 {
		writeAttachment(&buf, boundary, "application/pdf", "report.pdf", msg.PDFBytes)
	}

	fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	return buf.Bytes()
}

func writeAttachment(buf *bytes.Buffer, boundary, contentType, filename string, data []byte) {
	fmt.Fprintf(buf, "--%s\r\n", boundary)
	fmt.Fprintf(buf, "Content-Type: %s; name=%q\r\n", contentType, filename)
	fmt.Fprintf(buf, "Content-Transfer-Encoding: base64\r\n")
	fmt.Fprintf(buf, "Content-Disposition: attachment; filename=%q\r\n\r\n", filename)
	encoded := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		buf.WriteString(encoded[i:end])
		buf.WriteString("\r\n")
	}
}
