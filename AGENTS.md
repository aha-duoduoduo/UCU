# 项目说明

给在这个仓库里工作的智能体看：发布的硬要求、出错怎样恢复、验收做到哪里、先读哪份文档。发布方式、更新方式、验收项目或文档有增减时更新本文。

## 发布的硬要求

- 只在维护者明确说发布时才推送、打标签、发新版。平时合并到本地主线为止。
- 平时只加版本号的最后一位；要改中间一位，先问维护者。
- 发布前先读 [docs/release.md](docs/release.md)，再动更新机制的还要读 [docs/updates.md](docs/updates.md)。
- 发出去的 Mac 版会在用户空闲时自动装上，所以更新功能本身坏掉最严重：修复版也会送不到。改了更新代码，先按 docs/updates.md 的“验证”用真实的签名公证包走一遍，再发布。
- 包标识、签名团队和扩展公钥不能改：改了，用户已给的系统权限、设置和浏览器扩展会失效。
- 仓库是公开的：不写个人信息、内部地址和本机路径。不要绕过推送前的检查（`scripts/check-public.sh`）。

## 出错时怎样恢复

| 出错的地方 | 恢复办法 |
|---|---|
| 构建、签名、公证或核对标签失败 | 发布脚本在上传之前停下，用户不受影响。修好后重跑 |
| Mac 自动更新后，新版 20 秒内没有应答 | 自动换回旧版接着运行，这个版本不再自动安装 |
| Mac 自动更新后，换回旧版也失败 | 窗口和面板提示旧版的位置，由用户手动换回 |
| Windows 安装时替换文件失败 | 安装程序自动恢复全部旧文件 |
| Windows 装完后新版启动不了 | 还没有自动恢复 |
| 新版能启动，但功能有问题 | 还没有撤回已发布版本的步骤，也没有让已更新的用户退回旧版的办法：更新只认更高的版本号。只能修好后发一个更高的版本 |

## 验收

- 平时的改动：只跑和改动相关的测试，写法见 [CONTRIBUTING.md](CONTRIBUTING.md)。通过就结束。
- 发布前，各做一遍，全部通过就发布：
  1. `make vet`
  2. `GOOS=windows GOARCH=amd64 go build -trimpath ./...`
  3. `make test PKG="-timeout 300s ./..."`
  4. 改过浏览器扩展或网页工具的，再跑 `test/e2e` 里相关的真实浏览器测试。
- 发布后：确认发布页上有 `UCU.zip`、`UCU.dmg`、`UCU-Setup-amd64.exe` 三个文件；在 Mac 上装好新版，`ucu doctor` 显示的版本和权限都正常。到此为止。
- 会切换前台窗口的测试，只在没有人用这台电脑时跑。

## 先读哪份文档

| 要做的事 | 先读 |
|---|---|
| 发布、签名、打包、写发布说明、改扩展权限 | [docs/release.md](docs/release.md) |
| 改自动更新或 Windows 安装时的替换 | [docs/updates.md](docs/updates.md) |
| 改 Windows 版、Windows 安装程序，或在 Windows 上测试 | [docs/windows.md](docs/windows.md) |
| 改浏览器扩展、网页工具，或用真实智能体试网页 | [docs/web-tests.md](docs/web-tests.md) |
| 改点击、输入、截图、前台处理等做法 | [docs/design.md](docs/design.md)：每项做法的来由，删改之前先查 |
| 改某个应用的使用说明 | [docs/apps.md](docs/apps.md) |
| 改授权、确认、系统弹窗怎样告诉接入的程序 | [docs/requests.md](docs/requests.md) |
| 改界面文字或增加语言 | [docs/localization.md](docs/localization.md) |
| 改命令、工具、设置 | [docs/reference.md](docs/reference.md) 和 [docs/how-it-works.md](docs/how-it-works.md)，中英文两份一起改 |
| 找代码在哪里 | [DETAILS.md](DETAILS.md) |
| 看没做完的事 | [TODO.md](TODO.md) |
| 编译和测试 | [CONTRIBUTING.md](CONTRIBUTING.md)，中英文两份一起改 |
