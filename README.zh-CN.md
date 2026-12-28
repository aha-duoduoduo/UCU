<p align="center">
  <img src="docs/images/banner.webp" width="860" alt="UCU：智能体的光标，以及 Claude Code、Codex、Cursor、Pi、Antigravity 的标志">
</p>

<h1 align="center">UCU</h1>

<p align="center">你看你🌚</p>

<p align="center">
  <b>Mac 和 Windows 上的后台电脑操作，各个智能体共用一套。</b>
</p>

<p align="center">
  <a href="https://github.com/aha-duoduoduo/UCU/releases/latest"><img src="https://img.shields.io/badge/download-Mac%20%7C%20Windows-0A84FF" alt="下载"></a>
  <img src="https://img.shields.io/badge/macOS-14%2B-111111?logo=apple" alt="macOS 14+">
  <img src="https://img.shields.io/badge/Apple%20silicon-required-555555" alt="Apple 芯片">
  <img src="https://img.shields.io/badge/MCP-server-6E56CF" alt="MCP 服务">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2EA44F" alt="MIT 许可证"></a>
</p>

<p align="center">
  <a href="README.md">English</a> · 简体中文
</p>

UCU（Universal Computer Use）是又一个电脑操作工具，支持 Mac 和 Windows。Claude Code、Codex、Cursor、Pi、Antigravity 等支持 MCP 的智能体，都可以通过它在后台操作应用，不占用你的鼠标和键盘。

做它有两个目的：让各个智能体共用同一套电脑操作和授权；让本身不支持电脑操作的智能体也能用上。

## 一目了然的授权管理

<p align="center">
  <img src="docs/images/window.zh-CN.png" width="420" alt="UCU 窗口：正在操作、权限、控制项，以及分开列出的应用和网站名单">
</p>

- **按应用和网站授权。** 首次使用前先询问你，可以只允许本次会话，也可以始终允许或始终拒绝。
- **所有智能体共用一份名单。** 拒绝过的应用，换哪个智能体都一样拒绝。
- **随时暂停。** 菜单栏或系统托盘显示谁在操作哪个应用，连按三次 Esc 全部暂停。
- **危险操作先提醒。** 删除、发送、购买前有倒计时，可以取消；支付需要你明确同意。

<p align="center">
  <img src="docs/images/banner-approve.zh-CN.png" width="420" alt="授权横幅：智能体请求使用某个应用">
  &nbsp;
  <img src="docs/images/popover.zh-CN.png" width="286" alt="菜单栏面板：正在工作的智能体和“暂停所有智能体”">
</p>

## 系统权限框和密码框，在别处也能回答

智能体在 Mac 上工作时，常被管理员密码框或隐私权限框拦住。UCU 可以把这些框转给你接入的应用，人不在 Mac 前也能回答。

<p align="center">
  <img src="docs/images/system-dialog.zh-CN.png" width="760" alt="Mac 上的系统密码框由 UCU 转出，在手机上回答">
</p>

[接口](docs/requests.md)是公开的，任何应用都可以接入。同一作者的 [OrZen](https://github.com/aha-duoduoduo/OrZen) 已经接入，在 iPhone 上就能回答。

## 后台操作

<p align="center">
  <img src="docs/images/demo.gif" width="860" alt="录屏：智能体在后台操作 Mac 应用">
</p>

- **不打断你。** 不切换你正在用的窗口，不动你的鼠标、键盘焦点和剪贴板。别的桌面上的窗口也能操作。
- **看得见。** 每个智能体有自己的光标，显示它正在哪里操作。
- **多步一次完成。** 填表、处理多行资料，智能体可以一次交给 UCU 做完。
- **使用你的浏览器。** 装上扩展后，智能体可以在你已登录的浏览器里操作，只进入你允许的网站。

<p align="center">
  <img src="docs/images/hero.zh-CN.png" width="860" alt="两个智能体同时在后台操作文本编辑和计算器，各有自己的光标；菜单栏面板列出它们">
</p>

少数应用和效果只认真实输入。UCU 会等你停手后短暂借用鼠标和键盘，完成后立即还原。

## 安装

1. **下载。** [Mac 版](https://github.com/aha-duoduoduo/UCU/releases/latest)需要 macOS 14 及以上和 Apple 芯片；[Windows 版](https://github.com/aha-duoduoduo/UCU/releases/latest)需要 Windows 11 和 64 位英特尔或 AMD 处理器。Windows 安装包没有代码签名，系统提示时点“更多信息”，再点“仍要运行”。
2. **打开权限。** 在 Mac 上，按 UCU 窗口的提示打开辅助功能、录屏和输入监控。
3. **接入智能体。** 在 UCU 窗口里点智能体旁边的“接入”。[其他客户端](docs/reference.zh-CN.md#接入智能体)
4. **安装浏览器扩展（可选）。** 在 UCU 窗口的“控制”里点“安装”。[手动安装](docs/reference.zh-CN.md#安装扩展)

Mac 版自动更新，Windows 版有新版时提醒。

## 安全与隐私

- **先经你同意。** 智能体查看或操作任何应用、网站，都要先经你同意，随时可以撤回。
- **密码由你掌握。** 登录和两步验证由你完成。Mac 的系统密码，只有你选了“始终允许”才会保存在你的钥匙串里。
- **锁屏即停。** 屏幕锁定或显示器睡眠时，不做任何操作。临时离开可使用遮挡模式。
- **数据留在本机。** 没有账号和服务器，不收集使用数据，日志不记录输入的文字。

## 文档

- [参考](docs/reference.zh-CN.md)：接入、工具、命令行、设置、浏览器扩展、已知限制
- [工作原理](docs/how-it-works.zh-CN.md)
- [Windows 版](docs/windows.md)
- [参与开发](CONTRIBUTING.zh-CN.md)

## 致谢

UCU 借鉴了 [mac-computer-use](https://github.com/iamngoni/mac-computer-use)、[Cua Driver](https://github.com/trycua/cua)、[computer-use-mcp](https://github.com/minghinmatthewlam/computer-use-mcp) 和 [yabai](https://github.com/koekeishiya/yabai) 的做法，许可见 [THIRD_PARTY_NOTICES.zh-CN.md](THIRD_PARTY_NOTICES.zh-CN.md)。

## 许可证

[MIT](LICENSE)
