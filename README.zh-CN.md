<img src="internal/web/static/icon.png" width="96" alt="">

# Foldkite Windows 版

[English](README.md)

通过自己的 Wi-Fi 或手机热点，接收 iPhone 发来的照片、视频、文件、文字和链接，也能把文件和文字发回 iPhone。不用注册，不经过云端或任何服务器。

这个仓库是 Windows 程序。iPhone App 是另一个不开源的程序，**目前还没有上架 App Store**。

![主界面](site/window-zh.png)

## 功能

- 原样保存：HEIC、RAW、实况照片和视频都不压缩、不转换，文件日期是拍摄时间。也可以在 App 里选择把 HEIC 转成 JPG 再发送。
- 中断后从断点继续，重启电脑程序后也一样。
- 传很多照片时，建议让手机上的 App 开着。离开 App 后，iOS 17 和 18 大约 30 秒会暂停传输，iOS 26 或更新的系统可能会继续；重新打开 App 就会接着传。
- 每个文件都用 SHA-256 校验，通过后才放进你的文件夹。
- 扫一次码就能配对，可以配对多台 iPhone。
- 在窗口里选中收到的照片和文件（也可以全选），可以移到回收站，或者发回 iPhone。
- 照片和文件可以复制，或直接拖到其他软件里。照片可以按收到日期或拍摄日期排列。
- 把文件拖进窗口，就会发到 iPhone；也可以复制文件或截图，在窗口里按 Ctrl+V。iPhone 不在线也能先发，文件最多等 7 天，打开 App 就会收到。
- 在 iPhone 的“照片”“文件”或浏览器里点“分享”，选 Foldkite，就会直接传到电脑。
- 文字和链接可以互相发，点一下就复制。不会自动读取或同步剪贴板。
- 常驻托盘，窗口可以关掉。收到照片和文件时会弹通知，可以在设置里关掉。
- 传输时电脑不会自动睡眠。
- 支持简体中文和英文，默认跟随 Windows，也可以在窗口里选。

照片在 `用户文件夹\Foldkite\Photos\年-月`，其他文件在 `用户文件夹\Foldkite\Files`。在窗口左下角的“设置”→“保存位置”里可以换到别的文件夹或硬盘。

## 安装

从 [Releases](https://github.com/thomas-rep/foldkite/releases/latest) 下载 zip，解压后运行 `Foldkite.exe`。防火墙询问时，请允许**专用网络**。

**如果 Windows 提示“已保护你的电脑”：** 这是因为程序还没有签名，Windows 不认识发布者。先确认 zip 是从上面的链接下载的，再点**更多信息** → **仍要运行**。不需要关闭 SmartScreen 或杀毒软件。

支持 64 位 Windows 10 和 11。窗口使用微软的 WebView2，Windows 11 和多数 Windows 10 自带；没有时改用 Edge 或默认浏览器。

### 更新

有新版本时，窗口左下角会提示，程序不会自己下载或安装。下载新的 zip，右键点托盘图标退出 Foldkite，再替换 `Foldkite.exe`。配对和收到的文件都会保留。

### 让 AI 帮你安装

如果你在用能在电脑上执行命令的 AI 助手，比如 Claude Code、Codex 或 Cursor，把这句话发给它：

```text
请在这台 Windows 电脑上安装 Foldkite，按照这个说明操作：https://github.com/thomas-rep/foldkite/blob/main/INSTALL.md
```

[INSTALL.md](INSTALL.md) 里写了它该做什么、不能做什么。你只需要允许防火墙的提示，再用手机扫一次码。

## 安全和隐私

- 程序不收集任何数据，只为一件事连接互联网：每天向 GitHub 查询一次有没有新版本。请求里没有关于你、这台电脑或文件的任何信息；和访问任何网站一样，GitHub 能看到你的 IP 地址。在设置里关掉“检查新版本”，就不再查询。（显示窗口的 WebView2 是微软的组件。）
- 手机和电脑之间用 TLS 加密，手机只信任二维码里的那张证书。
- 二维码只在显示时和关掉后的 3 分钟内有效。之后每台手机有自己的密钥，可以在窗口里解除。
- 窗口背后的页面只能从这台电脑访问，并且需要密钥。
- 密钥在第一次运行时生成，保存在 `%AppData%\Foldkite`，不要把这个文件夹发给别人。

发现安全问题，请看 [SECURITY.md](SECURITY.md)。[隐私政策](https://thomas-rep.github.io/foldkite/zh/privacy.html)适用于这个程序和 iPhone App。

## 编译

使用 `go.mod` 里写的 Go 版本，命令见[英文说明](README.md#build)。

## 参与

欢迎帮忙改代码或翻译，issue 和 PR 可以用中文。怎么开始见 [CONTRIBUTING.md](CONTRIBUTING.md)，大部分代码不用 Windows 也能开发和测试。程序结构见 [docs/architecture.md](docs/architecture.md)，手机和电脑之间的协议见 [docs/protocol.md](docs/protocol.md)。

## 许可证

Copyright (C) 2026 Thomas Lane

代码使用 [GPLv3](LICENSE)：可以使用、修改和分发；分发修改版时，必须以同样的许可证公开源码。程序不提供任何担保。附带的第三方组件见 [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt)。

许可证只包括代码，不包括名字：发布修改版时，请换一个名字和图标。
