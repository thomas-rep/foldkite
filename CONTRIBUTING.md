# Contributing

Bug reports, translations and code are welcome. 中文的 issue 和 PR 也欢迎。

For anything larger than a fix, please open an issue first, so that we can agree on the idea before you spend time on it.

## Getting started

You need the Go version named in `go.mod`, and nothing else. Most of the program can be worked on without Windows:

    go run . -dir /tmp/received -config /tmp/foldkite/config.json
    go test ./...

On Linux and macOS the page opens in the browser, and there is no tray icon. Changes in `*_windows.go` have to be tried on Windows; please say in the pull request which version you used.

[docs/architecture.md](docs/architecture.md) shows how the parts fit together, [docs/protocol.md](docs/protocol.md) what phones and the PC say to each other.

The iPhone app is not in this repository. The protocol therefore has to stay compatible with apps already installed. Fields may be added, but not removed or given another meaning.

Agents find the short version in [AGENTS.md](AGENTS.md).

## Adding a language

1. Copy `internal/i18n/en.json` to a file named after the language, such as `de.json`, and translate the values. Leave the keys and everything in `{braces}` as they are. A text with `one` and `other` is a singular and a plural; if your language does not need both, write a single text.
2. Add the language to `Languages` and `matchLanguage` in `internal/i18n/i18n.go`.
3. Add it to both language lists in `internal/web/static/index.html`, under its own name.

`go test ./internal/i18n` finds missing texts and placeholders. Languages with more than two plural forms need a small extension of `Message`; open an issue and we will add it.

## Before you open a pull request

    gofmt -l .
    go vet ./... && GOOS=windows go vet ./...
    go test ./...

- Add a test that fails without your change, where that is possible.
- Texts the user sees belong in `internal/i18n`, in every language there is.
- New dependencies need a good reason. There are few, and users have to trust each of them with their photos.
- Comments explain why, not what.

By contributing, you agree that your contribution is licensed under the [GPL, version 3](LICENSE), like the rest of the program.

Please report security problems privately, see [SECURITY.md](SECURITY.md).
