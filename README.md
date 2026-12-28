<img src="internal/web/static/icon.png" width="96" alt="">

# Foldkite for Windows

[中文说明](README.zh-CN.md)

Receives photos, videos, files, texts and links from an iPhone over your own Wi-Fi or a personal hotspot, and sends files and texts back. No account, no cloud, no server in between.

This repository contains the Windows program. The iPhone app is a separate, closed-source program and is **not on the App Store yet**.

![Main window](site/window-light.png)

## What it does

- Originals, unchanged: HEIC, RAW, Live Photos and videos arrive as they are, dated by when they were taken. The app can also convert HEIC to JPG before sending.
- An interrupted transfer continues where it stopped, also after a restart.
- For many photos, keep the app open on the iPhone. After you leave it, iOS 17 and 18 pause a transfer after about 30 seconds; iOS 26 and later may let it continue. Open the app again to go on.
- Every file is checked with SHA-256 before it appears in your folder.
- Pair once by scanning a QR code. Several iPhones can be paired.
- Select received photos and files in the window, one by one or all at once, to move them to the Recycle Bin or send them back to the iPhone.
- Copy any selection of photos and files, or drag it into another program. Photos can be listed by the date received or taken.
- Drop files on the window to send them to the iPhone, or copy files or a screenshot and press Ctrl+V in it. The iPhone need not be online: files wait up to 7 days for the app to be opened.
- Send from other apps on the iPhone: in Photos, Files or the browser, tap Share and choose Foldkite.
- Send texts and links both ways. Click one to copy it. The clipboard is never read or synchronised by itself.
- Stays in the notification area; the window can be closed. A notification tells you what has arrived; you can switch it off.
- Keeps the PC from falling asleep by itself during a transfer.
- English and Simplified Chinese. It follows the language of Windows, or choose one in the window.

Photos go to `%USERPROFILE%\Foldkite\Photos\YYYY-MM`, other files to `%USERPROFILE%\Foldkite\Files`. Under “Settings” → “Save to” in the window you can choose another folder or drive.

## Install

Download the zip from [Releases](https://github.com/thomas-rep/foldkite/releases/latest), unpack it and run `Foldkite.exe`. When the firewall asks, allow **private networks**.

**If Windows says that it protected your PC:** the program is not signed yet, so Windows does not know its publisher. Make sure that you downloaded the zip from the link above, then choose **More info** → **Run anyway**. There is no need to switch off SmartScreen or your antivirus program.

Windows 10 or 11, 64-bit. The window uses Microsoft WebView2, which Windows 11 and most Windows 10 PCs already have; without it, Edge or the default browser is used.

### Updating

When there is a newer version, the window says so at the bottom left; nothing is downloaded or installed by itself. Download the zip, quit Foldkite from its icon in the notification area and replace `Foldkite.exe`. Pairings and received files stay.

### With an AI assistant

If you use an assistant that can run commands on your PC, such as Claude Code, Codex or Cursor, give it this sentence:

```text
Install Foldkite on this Windows PC. Follow https://github.com/thomas-rep/foldkite/blob/main/INSTALL.md
```

[INSTALL.md](INSTALL.md) tells it what to do and what to leave alone. You only have to answer the firewall and scan the code.

## Security and privacy

- The program collects nothing. It connects to the internet for one thing only: once a day it asks GitHub whether there is a newer version. The request contains nothing about you, your PC or your files; as with any website, GitHub sees your IP address. “Check for new versions” in the settings switches it off. (WebView2, which draws the window, is a Microsoft component.)
- The phone talks to the PC over TLS and trusts only the certificate it saw in the QR code.
- The QR code works only while it is shown and for three minutes after. Each phone then gets its own secret, which you can revoke in the window.
- The page behind the window is reachable only from this PC and needs a key.
- Keys are created on first start and stay in `%AppData%\Foldkite`. Do not share that folder.

To report a vulnerability, see [SECURITY.md](SECURITY.md). The [privacy policy](https://thomas-rep.github.io/foldkite/privacy.html) covers this program and the app.

## Build

With the Go version named in `go.mod`:

    go test ./...
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H windowsgui" -o Foldkite.exe .

In PowerShell, set `$env:GOOS` and `$env:GOARCH` first, or leave them out on a 64-bit PC.

The icon and version resource are in `rsrc_windows_*.syso`. After changing `icons/` or `winres.json`:

    go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --arch amd64,arm64

A new version needs its number in `startup.go`, `winres.json` and `CHANGELOG.md`, and a tag such as `v1.1.0`. The program compares these to find out whether it is up to date.

## Contributing

Help is welcome, with translations as well as with code. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to start; most of the program can be worked on without Windows. [docs/architecture.md](docs/architecture.md) describes how it is built and [docs/protocol.md](docs/protocol.md) how phones talk to it.

## License

Copyright (C) 2026 Thomas Lane

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License, version 3, as published by the Free Software Foundation. It comes without any warranty. See [LICENSE](LICENSE). Bundled components have their own licenses, see [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

The license covers the code, not the name: please give modified versions a different name and icon.
