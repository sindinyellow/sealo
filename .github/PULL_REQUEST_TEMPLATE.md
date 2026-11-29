## Summary
<!-- Briefly describe what this PR does and why -->

## Related Issue
<!-- Closes #... -->

## Checklist
- [ ] `CGO_ENABLED=0 go vet ./...` passes
- [ ] `CGO_ENABLED=0 go test -count=1 ./...` passes
- [ ] `pnpm --dir web exec tsc --noEmit` passes (if frontend modified)
- [ ] No secrets, `.env`, `.db`, or real customer phone numbers included
- [ ] Updated documentation / `.env.example` if configuration changed
