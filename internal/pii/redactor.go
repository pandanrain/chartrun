package pii

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// Mode determines how sensitive fields are redacted before leaving the server boundary.
type Mode string

const (
	ModeMask Mode = "mask"
	ModeHash Mode = "hash"
)

// RuleConfig is the persisted/API-editable configuration of PII redaction rules.
type RuleConfig struct {
	Mode        Mode     `json:"mode" yaml:"mode"`
	ColumnHints []string `json:"column_hints" yaml:"column_hints"`
}

// Redactor masks or hashes sensitive personal data (phone, email, ID cards, secrets)
// before returning sample rows to Coding Agents via chartrun mcp.
type Redactor struct {
	mu          sync.RWMutex
	mode        Mode
	columnHints []string
	patterns    []namedPattern
}

type namedPattern struct {
	name string
	re   *regexp.Regexp
	mask func(string) string
}

var (
	emailRe      = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	cnMobileRe   = regexp.MustCompile(`\b1[3-9]\d{9}\b`)
	intlPhoneRe  = regexp.MustCompile(`\+\d{1,3}[\s\-]?\d{3,4}[\s\-]?\d{3,4}[\s\-]?\d{2,4}`)
	cnIDCardRe   = regexp.MustCompile(`\b[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b`)
	cardNumberRe = regexp.MustCompile(`\b(?:\d[ -]*?){13,19}\b`)
)

var defaultColumnHints = []string{
	"phone", "mobile", "tel", "email", "mail", "id_card", "id_number", "ssn",
	"passport", "address", "password", "passwd", "secret", "token", "api_key",
	"bank_card", "credit_card", "iban", "real_name", "full_name",
}

// NewDefaultRedactor returns a Redactor with standard PII column heuristics and regex patterns.
func NewDefaultRedactor(mode Mode) *Redactor {
	if mode == "" {
		mode = ModeMask
	}
	return &Redactor{
		mode:        mode,
		columnHints: append([]string{}, defaultColumnHints...),
		patterns: []namedPattern{
			{
				name: "email",
				re:   emailRe,
				mask: maskEmail,
			},
			{
				name: "cn_id_card",
				re:   cnIDCardRe,
				mask: func(s string) string { return s[:3] + "***********" + s[len(s)-4:] },
			},
			{
				name: "cn_mobile",
				re:   cnMobileRe,
				mask: func(s string) string { return s[:3] + "****" + s[len(s)-4:] },
			},
			{
				name: "intl_phone",
				re:   intlPhoneRe,
				mask: func(s string) string {
					if len(s) <= 6 {
						return "***"
					}
					return s[:4] + "****" + s[len(s)-2:]
				},
			},
			{
				name: "card_number",
				re:   cardNumberRe,
				mask: func(s string) string {
					digits := onlyDigits(s)
					if len(digits) < 13 || len(digits) > 19 {
						return s
					}
					return "****-****-****-" + digits[len(digits)-4:]
				},
			},
		},
	}
}

// SnapshotConfig returns a copy of the active PII mode and column hints.
func (r *Redactor) SnapshotConfig() RuleConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	hints := append([]string{}, r.columnHints...)
	return RuleConfig{
		Mode:        r.mode,
		ColumnHints: hints,
	}
}

// UpdateConfig hot-reloads the PII redaction mode and column hints.
func (r *Redactor) UpdateConfig(cfg RuleConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cfg.Mode == ModeMask || cfg.Mode == ModeHash {
		r.mode = cfg.Mode
	}
	if cfg.ColumnHints != nil {
		cleaned := make([]string, 0, len(cfg.ColumnHints))
		seen := make(map[string]struct{}, len(cfg.ColumnHints))
		for _, h := range cfg.ColumnHints {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "" {
				continue
			}
			if _, ok := seen[h]; ok {
				continue
			}
			seen[h] = struct{}{}
			cleaned = append(cleaned, h)
		}
		r.columnHints = cleaned
	}
}

// AddColumnHints appends extra sensitive column name substrings to match case-insensitively.
func (r *Redactor) AddColumnHints(hints ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range hints {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			r.columnHints = append(r.columnHints, h)
		}
	}
}

// RedactRows returns a redacted copy of rows so original maps are not mutated.
func (r *Redactor) RedactRows(rows []map[string]any) []map[string]any {
	if len(rows) == 0 {
		return rows
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		cp := make(map[string]any, len(row))
		for col, val := range row {
			cp[col] = r.RedactValue(col, val)
		}
		out[i] = cp
	}
	return out
}

// RedactValue redacts a single column value based on column name heuristics and string regex patterns.
func (r *Redactor) RedactValue(colName string, val any) any {
	if val == nil {
		return nil
	}
	r.mu.RLock()
	mode := r.mode
	sensitive := r.isSensitiveColumnLocked(colName)
	r.mu.RUnlock()

	strVal, isString := val.(string)
	if sensitive {
		raw := strVal
		if !isString {
			raw = fmt.Sprint(val)
		}
		if strings.TrimSpace(raw) == "" {
			return val
		}
		if mode == ModeHash {
			return hashShort(raw)
		}
		return maskGeneric(raw)
	}
	if !isString || strVal == "" {
		return val
	}
	return r.RedactString(strVal)
}

// RedactString scans a free-form string and masks/hashes embedded PII tokens.
func (r *Redactor) RedactString(s string) string {
	r.mu.RLock()
	mode := r.mode
	r.mu.RUnlock()

	out := s
	for _, p := range r.patterns {
		out = p.re.ReplaceAllStringFunc(out, func(match string) string {
			if mode == ModeHash {
				return hashShort(match)
			}
			return p.mask(match)
		})
	}
	return out
}

func (r *Redactor) isSensitiveColumnLocked(colName string) bool {
	low := strings.ToLower(strings.TrimSpace(colName))
	for _, hint := range r.columnHints {
		if strings.Contains(low, hint) {
			return true
		}
	}
	return false
}

func maskEmail(s string) string {
	parts := strings.SplitN(s, "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	local := parts[0]
	if len(local) <= 2 {
		return "*@" + parts[1]
	}
	return local[:1] + "***" + local[len(local)-1:] + "@" + parts[1]
}

func maskGeneric(s string) string {
	runes := []rune(s)
	if len(runes) <= 2 {
		return "**"
	}
	if len(runes) <= 6 {
		return string(runes[:1]) + "***" + string(runes[len(runes)-1:])
	}
	return string(runes[:2]) + "****" + string(runes[len(runes)-2:])
}

func hashShort(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:8])
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
