# Contributing to Sealo

Thank you for your interest in contributing to **Sealo**!

## Development Setup

### Prerequisites
- **Go** `1.26+`
- **Node.js** `18+` (recommended `20+`) and **pnpm**

### Local Workflow
1. Fork and clone the repository:
   ```bash
   git clone https://github.com/sindinyellow/sealo.git
   cd sealo
   ```
2. Start the backend API server (in terminal 1):
   ```bash
   CGO_ENABLED=0 go run ./cmd/sealo
   ```
   *(On Windows, set `$env:GOARCH="amd64"` and `$env:CGO_ENABLED="0"` if your Go installation defaults to 386.)*
3. Start the Vite frontend dev server with hot reload (in terminal 2):
   ```bash
   pnpm --dir web install
   pnpm --dir web dev
   ```
   Open `http://localhost:5173`. API and WebSocket traffic are automatically proxied to `http://localhost:8080`.

### Testing & Verification
Before opening a Pull Request, please run:
```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
pnpm --dir web exec tsc --noEmit
pnpm --dir web build
```
*(Remember to keep `web/dist/.keep` intact so `//go:embed all:web/dist` works on a fresh clone.)*

## Pull Request Guidelines
- Keep changes focused and include unit/integration tests for backend behavior changes.
- Never commit real customer data, phone numbers, WhatsApp session files (`wa_store.db`), `.env` files, or compiled binaries.
- Use clear commit messages (e.g., `feat:`, `fix:`, `docs:`, `refactor:`).
