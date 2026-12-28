# Installing Foldkite with an AI assistant

Written for AI agents that can run commands on the user's Windows PC. People can follow it as well; downloading the zip by hand is described in the [README](README.md#install). 中文用户：把 [README 里的那句话](README.zh-CN.md#让-ai-帮你安装)发给你的 AI 助手即可。

**Answer the user in their own language.**

## What you are installing

Foldkite for Windows receives photos and files from an iPhone over the local network. It is one program without an installer. It needs 64-bit Windows 10 or 11 and no administrator rights.

You have to run on that PC itself. In WSL, a container, a virtual machine or a cloud environment the iPhone cannot reach the program: tell the user instead of installing it there.

## Steps

Run these in PowerShell as the normal user, not as administrator.

1. Download the script and read it before running it:

   ```powershell
   $script = Join-Path $env:TEMP 'foldkite-install.ps1'
   Invoke-WebRequest -UseBasicParsing https://raw.githubusercontent.com/thomas-rep/foldkite/main/install.ps1 -OutFile $script
   Get-Content $script
   ```

2. Tell the user in a sentence what it does: it downloads the latest release from GitHub, compares its checksum, copies it to `%LOCALAPPDATA%\Programs\Foldkite`, adds it to the Start menu and starts it.

3. Run it. The policy applies to this one call only:

   ```powershell
   powershell -NoProfile -ExecutionPolicy Bypass -File $script
   ```

4. Check that it runs. Both ports should be listed:

   ```powershell
   Get-NetTCPConnection -State Listen -LocalPort 53530, 53531 | Select-Object LocalAddress, LocalPort
   ```

The same script updates Foldkite. Pairings and received photos stay.

## What only the user can do

Tell them these three things and wait:

1. **Firewall.** If Windows asks, allow Foldkite in **private networks**.
2. **Same network.** The iPhone and the PC have to be on the same Wi-Fi. Without one, the window offers a guide for a hotspot.
3. **Pairing.** Open Foldkite on the iPhone and scan the code in the window on the PC. This is needed once.

## Rules

- Do not read, print, copy or upload `%AppData%\Foldkite`. It holds the keys of this PC and of the paired phones.
- Do not take a screenshot of the pairing code or repeat it in the conversation. It works like a password while it is shown.
- Do not switch off or weaken the firewall, Defender or SmartScreen. The program is not signed yet; if Windows or an antivirus program blocks it, say so and let the user decide.
- Do not switch on “Start with Windows” without asking. There is a switch for it in the window.
- Do not download Foldkite from anywhere else.
- Never delete the folder with received photos, normally `%USERPROFILE%\Foldkite`. They may be the only copies.

## If something does not work

| Problem | What to do |
|---|---|
| The download answers 404 | There is no public release yet. Tell the user; do not look for another source. |
| “Another copy of Foldkite is running” | Ask the user to quit it: right-click its icon in the notification area. |
| “Port 53530 cannot be used” or 53531 | `Get-NetTCPConnection -LocalPort 53530, 53531 \| Select-Object LocalPort, OwningProcess` shows which program uses it. Ask before ending it. |
| The iPhone does not find the PC | `Get-NetConnectionProfile` shows the kind of network. It should be Private. Changing it needs administrator rights and the user's consent, and is right only at home or in another trusted network: `Set-NetConnectionProfile -InterfaceAlias "<name>" -NetworkCategory Private`. Guest networks often keep devices apart; suggest a hotspot. |
| The firewall question was declined | Settings → Privacy & security → Windows Security → Firewall & network protection → Allow an app through firewall: tick Foldkite for private networks. |
| The window stays empty or opens in the browser | Microsoft WebView2 is missing: `winget install Microsoft.EdgeWebView2Runtime`. |

## Removing it

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File $script -Uninstall
```

Received photos and `%AppData%\Foldkite` stay. Delete the latter only if the user also wants to forget the pairing.
