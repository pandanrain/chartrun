package notifier

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net/mail"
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

func sanitizeHeaderValue(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return strings.TrimSpace(v)
}

// extractEnvelopeAddress parses "Display Name <user@host>" into bare "user@host" for SMTP MAIL FROM / RCPT TO.
func extractEnvelopeAddress(raw string) (string, error) {
	clean := sanitizeHeaderValue(raw)
	if clean == "" {
		return "", fmt.Errorf("empty email address")
	}
	addr, err := mail.ParseAddress(clean)
	if err != nil {
		return "", fmt.Errorf("invalid email address %q: %w", clean, err)
	}
	return addr.Address, nil
}

// Send formats a MIME multipart email (text body + optional PNG/PDF attachment) and sends it via SMTP.
func (s *SMTPSender) Send(_ context.Context, msg Message) error {
	if strings.TrimSpace(s.Cfg.Host) == "" || strings.TrimSpace(s.Cfg.From) == "" || len(s.Cfg.To) == 0 {
		return fmt.Errorf("smtp requires host, from, and at least one recipient")
	}
	envelopeFrom, err := extractEnvelopeAddress(s.Cfg.From)
	if err != nil {
		return fmt.Errorf("smtp from: %w", err)
	}
	envelopeTo := make([]string, 0, len(s.Cfg.To))
	headerTo := make([]string, 0, len(s.Cfg.To))
	for _, rawTo := range s.Cfg.To {
		if strings.TrimSpace(rawTo) == "" {
			continue
		}
		addr, err := extractEnvelopeAddress(rawTo)
		if err != nil {
			return fmt.Errorf("smtp recipient: %w", err)
		}
		envelopeTo = append(envelopeTo, addr)
		headerTo = append(headerTo, sanitizeHeaderValue(rawTo))
	}
	if len(envelopeTo) == 0 {
		return fmt.Errorf("smtp requires at least one valid recipient")
	}

	raw := buildMIMEMessage(sanitizeHeaderValue(s.Cfg.From), headerTo, msg)
	port := strings.TrimSpace(s.Cfg.Port)
	if port == "" {
		port = "587"
	}
	addr := strings.TrimSpace(s.Cfg.Host) + ":" + port
	var auth smtp.Auth
	if s.Cfg.Username != "" {
		auth = smtp.PlainAuth("", s.Cfg.Username, s.Cfg.Password, strings.TrimSpace(s.Cfg.Host))
	}
	if s.SendFunc != nil {
		return s.SendFunc(addr, auth, envelopeFrom, envelopeTo, raw)
	}
	if port == "465" {
		return sendMailImplicitTLS(addr, strings.TrimSpace(s.Cfg.Host), auth, envelopeFrom, envelopeTo, raw)
	}
	return smtp.SendMail(addr, auth, envelopeFrom, envelopeTo, raw)
}

func sendMailImplicitTLS(addr, host string, auth smtp.Auth, from string, to []string, msg []byte) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func buildMIMEMessage(from string, to []string, msg Message) []byte {
	boundary := "chartrun-boundary-8f92c1"
	var buf bytes.Buffer
	subject := sanitizeHeaderValue("[Chartrun] " + msg.Title)
	encodedSubject := mime.BEncoding.Encode("utf-8", subject)
	fmt.Fprintf(&buf, "From: %s\r\n", sanitizeHeaderValue(from))
	fmt.Fprintf(&buf, "To: %s\r\n", strings.Join(to, ", "))
	fmt.Fprintf(&buf, "Subject: %s\r\n", encodedSubject)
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
		name := sanitizeHeaderValue(msg.AttachmentName)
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
