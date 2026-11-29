# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in **Sealo**, please **do not** disclose it in a public GitHub Issue.

Please report it privately using **GitHub Security Advisories**:
- Open a private vulnerability report via the repository's **Security -> Advisories -> Report a vulnerability** page (`https://github.com/sindinyellow/sealo/security/advisories/new`).

Please include:
- A clear description of the vulnerability and potential impact
- Steps to reproduce or a minimal proof-of-concept
- Affected version / commit hash

We aim to acknowledge reports within **72 hours** and provide a remediation plan or patch as quickly as possible.

## Production Deployment Security Checklist

When self-hosting Sealo in production:
- Always deploy behind a TLS-terminating reverse proxy (HTTPS / WSS) such as Caddy or Nginx.
- Set a strong explicit `SEALO_JWT_SECRET` (32+ random characters) via environment variables.
- Configure `SEALO_ALLOWED_ORIGINS` to your exact workspace origin (e.g., `https://crm.example.com`).
- Restrict host firewall ports so the database and internal HTTP port are not unnecessarily exposed.
- Back up SQLite databases using `sqlite3 ... ".backup ..."` rather than raw file copy while WAL mode is active.
