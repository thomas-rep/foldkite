# Architecture

Foldkite is one executable without an installer. It runs as two processes:

```
 iPhone ──TLS, port 53530──▶ receiver ──▶ files on disk
                                ▲
                                │ http://127.0.0.1:53531
                                │
 user ───────────────────────▶ window (same exe, started with -window)
```

- The **receiver** keeps running in the notification area. It holds the port phones connect to, the files and all state.
- The **window** is a WebView2 control that shows a page served by the receiver. It exists only while it is open, so closing it frees all of its memory, and nothing that goes wrong in it can interrupt a transfer.

## Packages

| Package | Responsibility |
|---|---|
| `main` | Command line, wiring, a second start of the program, standard folders |
| `internal/server` | Both HTTP APIs: one for phones, one for the window |
| `internal/store` | Files received from phones |
| `internal/outbox` | Files on their way to phones |
| `internal/texts` | Texts and links, in both directions |
| `internal/phones` | Paired phones and whether they are online |
| `internal/identity` | Certificate, secrets, addresses, content of the QR code |
| `internal/i18n` | All texts, in all languages |
| `internal/web` | The page: HTML, CSS and JavaScript modules, embedded in the exe |
| `internal/desktop` | Everything specific to Windows |
| `internal/notices` | Collects what has arrived for one notification |
| `internal/theme` | Whether the window is light, dark or follows Windows |
| `internal/updates` | Asks GitHub once a day whether there is a newer version |
| `internal/files` | Small helpers for files and names |

`server` depends on the packages below it; they do not know about HTTP or about each other, except that `outbox` asks `phones` who is paired. The server reaches Windows only through the `Shell` interface, which tests replace.

Files ending in `_windows.go` call Win32 directly, without cgo. Their counterparts ending in `_other.go` do just enough to run and test the program on Linux and macOS, where the page opens in the browser.

## Rules the code relies on

- **What is visible is complete.** An upload grows as `.partial/<key>.part` and gets its real name only after its SHA-256 has been checked.
- **The length of the `.part` file is the only record of progress.** Chunks are verified before they are written, so there is nothing that could contradict the file after a crash.
- **Every request can be repeated.** Phones lose their connection at any moment, including between our work and their receipt of the answer.
- **Nothing overwrites a file.** The same name with other content becomes `name (2).ext`; the same content is kept once.
- **The list of photos only grows while the program runs.** The window asks for the latest ones all the time and fetches older ones by their position in this list. Sorted by the date taken (`taken.go`), new photos can end up anywhere, so there the last photo shown marks the place to go on at.
- **Only `internal/updates` connects to the internet.** The README and the privacy policy promise what it sends: nothing but the request itself. It never downloads or installs anything.
- **State on disk is replaced as a whole** (`files.WriteJSON`), or appended line by line (`received.jsonl`), so a crash cannot leave half of it.
- **The list of received files moves with the folder.** When the user chooses another one, `Store.Continue` writes a complete `received.jsonl` there. Records of files that stayed behind name their old folder in `root`, and `places.json` lists all earlier folders. A file that is not where it was put is looked for in all of these places (`places.go`). `Store.Former` tells the user which earlier folders can be deleted; it looks at what is really in them, and the server asks again right before one goes to the Recycle Bin. Requests hold `Server.folder` for reading, so the folder never changes in the middle of one.

## Files

`%USERPROFILE%\Foldkite` is the standard folder; the user may have chosen another one.

| Path | Content |
|---|---|
| `%USERPROFILE%\Foldkite\Photos`, `Files` | Received files |
| `%USERPROFILE%\Foldkite\ToPhone` | Files sent to phones |
| `%USERPROFILE%\Foldkite\.partial` | Hidden. Unfinished uploads, `received.jsonl`, `outbox.json`, `places.json` |
| `%AppData%\Foldkite\config.json` | Certificate and secrets of this PC |
| `%AppData%\Foldkite\devices.json` | Paired phones and their secrets |
| `%AppData%\Foldkite\settings.json` | Chosen language |
| `%AppData%\Foldkite\texts.json` | The latest 200 texts and links |
| `%AppData%\Foldkite\theme.json` | Whether the window is light, dark or follows Windows |
| `%AppData%\Foldkite\notices.json` | Whether to show notifications |
| `%AppData%\Foldkite\updates.json` | The latest version, when it was looked up, and whether to look at all |
| `%AppData%\Foldkite\folder.json` | Chosen folder for received files |
| `%AppData%\Foldkite\foldkite.log` | Log |

## The window's page

The page is plain HTML, CSS and ES modules. There is no build step and no dependency; edit a file, run `go run .` and reload. `main.js` asks for `/state` every second or two and draws the result; the other modules each draw one part. The page may only run its own scripts (see `ContentSecurityPolicy`), so inline scripts and styles do not work.

The receiver runs in the background, and Windows keeps windows opened by background processes behind the active one. Therefore the page asks the window process, not the receiver, to open folders and photos (`openForPage`).

## Who is trusted

- Phones are recognised by a secret of their own, sent over TLS. The certificate is pinned: its hash is in the QR code.
- The secret in the QR code only lets a phone introduce itself, while the code is on the screen and three minutes longer.
- A paired phone can add files and texts, ask whether files it can name are here, and fetch what was sent to it. It cannot list, read, change or delete anything else, or let in another phone.
- Removing a phone revokes its secret and changes the QR code.
- The page needs a key that is passed to the window on the command line and then kept in a cookie. Requests are also checked for `Host` (DNS rebinding) and `Origin` (other websites). A second start of the program does not send this key to whoever holds the port, but one derived from it that can only show the window.
- A text from a phone is only shown and copied. The window opens an address in it when the user clicks, and nothing but `http` and `https` (`isWebLink`).
- File names from phones are never used as paths. See `files.SafeName`.
