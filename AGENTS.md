# For AI agents

**Asked to install Foldkite?** Follow [INSTALL.md](INSTALL.md). Nothing has to be built for that.

**Working on the code?** Read [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/architecture.md](docs/architecture.md) first. In short:

- Go, version as in `go.mod`; no other tools. The program also runs on Linux and macOS, where the page opens in the browser:
  `go run . -dir /tmp/received -config /tmp/foldkite/config.json`
- Before you are done: `gofmt -l .`, `go vet ./...`, `GOOS=windows go vet ./...`, `go test ./...`
- The phone protocol ([docs/protocol.md](docs/protocol.md)) must stay compatible with apps already installed: fields may be added, never removed or given another meaning.
- Nothing may weaken these: a file becomes visible only after its checksum has been verified; nothing is overwritten; a photo is never reported as stored if it is not.
- Texts the user sees belong in `internal/i18n`, in every language. A test finds missing and unused ones.
- `*_windows.go` cannot be tested on other systems. Say so in the pull request instead of claiming that it works.
- No new dependencies without a good reason.
