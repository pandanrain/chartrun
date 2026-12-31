# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in Chartrun (such as authentication bypass, SQL guard bypass, SSRF, secret leakage, or privilege escalation), please report it privately via GitHub Security Advisories rather than opening a public issue.

Please include:
- A clear description of the issue and affected component.
- Minimal reproduction steps or a proof-of-concept request.
- Expected vs. actual behavior and potential impact.

## Security Model Highlights

- **Credentials at Rest**: Data source secrets, SMTP passwords, IM tokens, and BYOK keys are encrypted at rest with AES-256-GCM using `CHARTRUN_MASTER_KEY` (or the auto-generated key stored with `0600` permissions in `~/.chartrun`).
- **Read-Only MCP Sandbox**: `chartrun mcp` enforces read-only SQL lexing (`internal/sqlguard`), automatic `LIMIT` capping, and configurable PII redaction (`internal/pii`).
- **SSRF & Header Protections**: Outbound HTTP extractors, webhook senders, and data-source connection tests block loopback/private/link-local/cloud-metadata IP ranges and hostnames; SMTP headers strip CRLF sequences.
- **Session & RBAC**: Console sessions use HttpOnly cookies, password rotation invalidates existing sessions, and Pro RBAC enforces role and project-scope isolation on the server.
- **License Signing Keys**: Never commit `.chartrun-license.env`, `*.license.env`, or private `*.key` files; keep signing keys strictly outside version control.
