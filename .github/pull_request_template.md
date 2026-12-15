## Summary

<!-- What changed and why. Link issues with Fixes #123 / Refs #abc. -->

## Changes

- 
- 

## Testing

- [ ] `go vet ./...` clean and `gofmt -l .` empty
- [ ] `go test ./...` passes
- [ ] Frontend typecheck clean (`npm --prefix frontend-react run build` if UI changed)
- [ ] Helm lint + template render pass (if the chart changed)
- [ ] Docker image builds (if `deploy/docker/` changed)

## Screenshots (UI changes)

<!-- Before/after, 1920px, dark Default theme unless it's a theme shot. -->

## Compatibility & changelog

- [ ] `changelogs/1.0.0.md` updated (or docs-only/internal — no entry needed)
- [ ] Docs updated (`docs/`, README, INSTALL) where behavior changed
- [ ] No breaking changes — or any API/config/data-layout/env/permission breakage is called out under Summary
