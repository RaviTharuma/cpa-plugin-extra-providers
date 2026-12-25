# Extra Providers (`extra-providers`)

C-ABI v2 provider plugin supporting Z.ai/BigModel Coding Plan (trial-first fallback), Cursor, CodeBuddy, Accio, Qoder, and Loomy.

Built on CLIProxyAPI Plugin ABI v2 (`cliproxy_plugin_init_v2`, schema v16).

## Build

```bash
CGO_ENABLED=1 go build -trimpath -buildmode=c-shared -o dist/extra-providers.$(go env GOOS | sed 's/darwin/dylib/;s/linux/so/;s/windows/dll/') .
```

## Test

```bash
go test -race ./...
go vet ./...
```

## License

MIT
