<p align="center">
  <img src="docs/images/banner.webp" width="860" alt="UCU：智能体的光标，以及 Claude Code、Codex、Cursor、Pi、Antigravity 的标志">
</p>

<h1 align="center">UCU</h1>

<p align="center">
  你看你，又急🌚<br>
  You See You 🌚
</p>

<p align="center">
  <b>Mac 与 Windows 上的后台电脑操作，所有智能体共用。</b>
</p>

<p align="center">
  <a href="https://github.com/aha-duoduoduo/UCU/releases/latest"><img src="https://img.shields.io/badge/下载-Mac%20%7C%20Windows-0A84FF" alt="下载 Mac 或 Windows 版"></a>
  <img src="https://img.shields.io/badge/macOS-14%2B%20Apple%20芯片-111111?logo=apple" alt="macOS 14 及以上，需要 Apple 芯片">
  <img src="https://img.shields.io/badge/Windows-11%2064%20位-555555" alt="Windows 11 64 位">
  <img src="https://img.shields.io/badge/MCP-服务-6E56CF" alt="MCP 服务">
  <a href="LICENSE"><img src="https://img.shields.io/badge/许可证-MIT-2EA44F" alt="MIT 许可证"></a>
</p>

<p align="center">
  <a href="https://ucu.orzen.app/zh">官网</a> · <a href="README.md">English</a> · 简体中文
</p>

<br>

<h3 align="center">UCU 是又一个电脑操作工具（或许更好）</h3>

<p align="center">
  让所有智能体共用一套后台操作与授权，也让原本没有电脑操作的智能体能够用上<br>
  速度更快，Token 消耗量更少<br>
  更好的权限审批，以及与 <a href="https://github.com/aha-duoduoduo/OrZen">OrZen</a> 这样的 ADE 更好地配合
</p>

<br>

<p align="center">
  <img src="docs/images/hero.zh-CN.png" width="880" alt="两个智能体同时在后台操作文本编辑与计算器，各自带有独立光标，菜单栏面板列出正在运行的任务">
</p>

<br>

- **按应用和网站授权**：首次操作前都会先询问，所有智能体共用同一份授权配置。
- **远程答复 Mac 系统弹窗**：把 Mac 的权限弹窗和管理员密码框转发给接入的应用（例如 [OrZen](https://github.com/aha-duoduoduo/OrZen)），不在电脑前也能批准或输入密码。
- **尽可能后台操作**：尽可能做到不切换你正在使用的窗口，不占用你的鼠标、键盘焦点与剪贴板。
- **离开时遮挡屏幕**：临时离开可以开启遮挡模式，用黑幕盖住屏幕，但让智能体继续工作。

## 为什么做 UCU

- **统一体验**：Harness 越来越多，有的自带 Computer Use，有的没有，甚至有些只在 Desktop 里提供、CLI 无法使用；还有些只有桌面操作却没有浏览器扩展，各家能力不统一。
- **统一权限**：每家 Harness 可以访问和操作的应用与网站都需要单独批准、单独管理，切换 Harness 需要重新配置和批准权限。
- **支持悬停等真实鼠标操作**：绝大多数 Computer Use 都希望不抢占用户鼠标，但像“悬停测试”这类操作需要真实鼠标才能触发。
- **处理 Mac 系统弹窗**：离开电脑让智能体自动工作时，只要弹出管理员密码框或隐私权限框，整个任务就只能停在那里等待；通过 UCU 的接口，ADE（例如 [OrZen](https://github.com/aha-duoduoduo/OrZen)）可以无需远程桌面，直接批准权限或输入密码。
- **多个智能体同时工作**：同时运行多个任务时，不少 Computer Use 同一时间只能让一个 Agent 操作电脑。

## 目录

- [快速开始](#快速开始)
- [实测对比](#实测对比)
- [按应用和网站授权](#按应用和网站授权)
- [远程答复 Mac 系统弹窗](#远程答复-mac-系统弹窗)
- [遮挡模式](#遮挡模式)
- [后台操作](#后台操作)
- [安全与隐私](#安全与隐私)
- [文档](#文档) · [参与开发](#参与开发) · [致谢](#致谢) · [许可证](#许可证)

## 快速开始

### 0. 确认系统要求

- **Mac**：需要 **Apple 芯片**与 **macOS 14 及以上**。
- **Windows**：需要 **Windows 11（64 位英特尔或 AMD 处理器）**。

### 1. 下载并安装

从 [Releases](https://github.com/aha-duoduoduo/UCU/releases/latest) 下载对应系统的安装包并安装。

### 2. 开启系统权限（仅 Mac）

打开 UCU 窗口，按照提示依次允许**辅助功能**、**录屏与系统录音**和**输入监控**三项权限。

### 3. 接入智能体

在 UCU 窗口里找到你要使用的智能体（支持 Claude Code、Codex、Antigravity、Pi），点击旁边的**接入**。

如果使用其他支持 MCP 的客户端，可以查看[接入说明](docs/reference.zh-CN.md#接入智能体)。

### 4. 安装浏览器扩展（建议）

如果希望智能体更好地操作你已经登录的浏览器，请**安装**浏览器扩展。

需要通过浏览器的开发者模式加载；手动安装步骤见[浏览器扩展说明](docs/reference.zh-CN.md#安装扩展)。

## 实测对比

Mac 与 Windows 各 10 项日常桌面与网页任务，每项运行 3 轮（每组共 30 次），所有界面操作均由被测工具完成。用时、读入 Token 与前台占用均越低越好。

### Codex（GPT-6.1 Terra · 中档思考）

<table>
  <thead>
    <tr>
      <th align="left">平台</th>
      <th align="left">工具</th>
      <th align="right">完成次数</th>
      <th align="right">平均单次用时</th>
      <th align="right">平均读入 Token（含缓存）</th>
      <th align="right">占用前台总计</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td rowspan="2"><b>Mac</b></td>
      <td><b>UCU</b></td>
      <td align="right">27 / 30</td>
      <td align="right"><b>26.6 秒</b> <code>-25%</code></td>
      <td align="right"><b>20.9 万</b> <code>-30%</code></td>
      <td align="right"><b>2 秒</b> <code>-97%</code></td>
    </tr>
    <tr>
      <td>Codex 自带</td>
      <td align="right">27 / 30</td>
      <td align="right">35.7 秒</td>
      <td align="right">29.8 万</td>
      <td align="right">73 秒</td>
    </tr>
    <tr>
      <td rowspan="2"><b>Windows</b></td>
      <td><b>UCU</b></td>
      <td align="right"><b>28 / 30</b></td>
      <td align="right"><b>36.9 秒</b> <code>-32%</code></td>
      <td align="right"><b>24.7 万</b> <code>-43%</code></td>
      <td align="right"><b>238 秒</b> <code>-77%</code></td>
    </tr>
    <tr>
      <td>Codex 自带</td>
      <td align="right">17 / 30</td>
      <td align="right">54.5 秒</td>
      <td align="right">43.0 万</td>
      <td align="right">1023 秒</td>
    </tr>
  </tbody>
</table>

### Pi（DeepSeek V4.1 Flash · 最高档思考）

<table>
  <thead>
    <tr>
      <th align="left">平台</th>
      <th align="left">工具</th>
      <th align="right">完成次数</th>
      <th align="right">平均单次用时</th>
      <th align="right">平均读入 Token（含缓存）</th>
      <th align="right">占用前台总计</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td rowspan="2"><b>Mac</b></td>
      <td><b>UCU</b></td>
      <td align="right">30 / 30</td>
      <td align="right"><b>73.5 秒</b> <code>-73%</code></td>
      <td align="right"><b>43.7 万</b> <code>-79%</code></td>
      <td align="right"><b>93 秒</b> <code>-93%</code></td>
    </tr>
    <tr>
      <td>Cua</td>
      <td align="right">30 / 30</td>
      <td align="right">272.1 秒</td>
      <td align="right">206.9 万</td>
      <td align="right">1355 秒</td>
    </tr>
    <tr>
      <td rowspan="2"><b>Windows</b></td>
      <td><b>UCU</b></td>
      <td align="right">29 / 30</td>
      <td align="right"><b>92.8 秒</b> <code>-69%</code></td>
      <td align="right"><b>63.8 万</b> <code>-73%</code></td>
      <td align="right"><b>817 秒</b> <code>-83%</code></td>
    </tr>
    <tr>
      <td>Cua</td>
      <td align="right">27 / 30</td>
      <td align="right">297.8 秒</td>
      <td align="right">232.8 万</td>
      <td align="right">4753 秒</td>
    </tr>
  </tbody>
</table>

<details>
<summary>查看测试规则与十项任务清单</summary>

- **测试规则**：所有打开、编辑、保存、导出、打印与修改设置操作均要求由被测工具在界面里完成，不允许使用命令行绕开；做错、出错或超过 10 分钟均计为失败，访问请求全部自动允许。
- **十项任务**：整理下载文件夹、表格添加合计行并保存、修改文稿并导出 PDF、修改一项系统设置、在聊天程序里给指定联系人发送两条消息、阅读邮件后建立日程并回信、在网页上按三张小票填写报销单、在 405 条滚动列表里找到指定退款并处理、比较三家供应商报价并撰写备忘、网页活动报名（第一场已满）。
- **测试版本**：Codex 命令行 0.179.0、Pi 1.10.0、UCU 为 0.5.0 之前的测试版本。两组分别在同一智能体内部对比工具，不跨模型比较。

</details>

## 按应用和网站授权

<p align="center">
  <img src="docs/images/window.zh-CN.png" width="420" alt="UCU 窗口：正在操作、权限、控制项，以及分开列出的应用和网站名单">
</p>

- **首次使用先询问**：智能体第一次查看或操作任何应用、网站前，都会弹出授权横幅；你可以选择允许本次会话、拒绝，或设为始终允许、始终拒绝。
- **所有智能体共用名单**：应用与网站名单对所有接入的智能体一起生效，拒绝永远优先——拒绝过的应用或网站，切换任意智能体来请求都会被拦截。
- **危险操作先提醒**：删除、发送、购买之前会启动可以取消的倒计时；支付页面需要你明确批准。
- **随时暂停全部智能体**：在菜单栏或系统托盘里可以随时查看正在运行的智能体与应用，连续按下三次 `Esc` 会立刻暂停所有智能体。

<p align="center">
  <img src="docs/images/banner-approve.zh-CN.png" width="420" alt="授权横幅：智能体请求操作某个应用">
  &nbsp;
  <img src="docs/images/popover.zh-CN.png" width="286" alt="菜单栏面板：正在运行的智能体与暂停开关">
</p>

## 远程答复 Mac 系统弹窗

<p align="center">
  <img src="docs/images/system-dialog.zh-CN.png" width="760" alt="Mac 上的系统密码框由 UCU 转出，在手机上答复">
</p>

- **把系统弹窗转出电脑**：是的，你可以在手机上批准 Mac 的隐私权限弹窗，或者直接输入电脑密码（目前仅支持 Mac）。
- **密码弹窗和自动填写**：面对反复请求密码的程序，选择“始终允许”后会从你的本机钥匙串自动填写，规则随时可以在窗口里移除。
- **开放接入接口**：弹窗转发[接口](docs/requests.md)向任何应用开放。本作者的 [OrZen](https://github.com/aha-duoduoduo/OrZen) 已经接入，可以在 iPhone 上通过 Face ID 确认并答复。

## 遮挡模式

- **离开时盖住屏幕，智能体照常工作**：系统锁屏后智能体无法继续操作。在菜单栏或系统托盘里开启遮挡模式后，所有显示器会覆盖黑幕，只显示时间与使用过 UCU 的智能体图标，智能体在背后继续完成任务，电脑也不会进入睡眠或屏幕保护。
- **触碰键盘或鼠标即刻锁屏**：遮挡生效后，一旦有人触碰键盘、移动鼠标或插拔显示器，电脑会立刻锁屏并停止所有智能体，必须输入你的密码才能回到桌面。

## 后台操作

至于后台点击、操作浏览器标签页和连续执行多步操作，本就是电脑操作工具应该具备的基础能力，UCU 只是尽可能让这些功能更快、更节约 Token。

<p align="center">
  <img src="docs/images/demo.gif" width="860" alt="录屏：智能体在后台操作 Mac 应用">
</p>

- **不打断当前工作**：不切换当前使用的窗口，不占用你的鼠标、键盘焦点与剪贴板；Mac 上位于其他桌面或全屏应用背后的窗口也能照常操作。
- **各自有独立光标**：每个智能体都有自己的虚拟光标，显示它当前在哪里点击或输入，多个智能体可以同时在不同应用里工作。
- **连续步骤一次完成**：填写表单或处理多行资料时，智能体可以把一整段流程一次交给 UCU 连续执行。
- **使用你的浏览器**：安装扩展后，智能体可以在你已经登录的浏览器里后台打开并操作标签页，只进入你允许的网站。

对于悬停菜单、悬停测试以及少数只接受真实输入的应用或界面，UCU 会等待你停止操作后短暂借用鼠标与键盘，完成后立刻还原。

## 安全与隐私

- **先经你同意**：智能体查看或操作任何应用、网站，都必须先经过你同意，且随时可以撤回。
- **密码由你掌握**：登录与两步验证始终由你完成。Mac 的系统密码只有在你选择“始终允许”后，才会保存在你的钥匙串里。
- **锁屏即停**：屏幕锁定或显示器睡眠时，停止执行任何操作。临时离开可使用遮挡模式。
- **数据留在本机**：没有账号，没有服务器，不收集使用数据；操作日志不记录输入的文字内容。

## 文档

- [参考文档](docs/reference.zh-CN.md)：接入方式、工具列表、命令行、设置项、浏览器扩展与已知限制
- [工作原理](docs/how-it-works.zh-CN.md)：整体架构与后台操作实现细节
- [系统弹窗转发接口](docs/requests.md)：接入并答复 UCU 授权与 Mac 系统弹窗
- [Windows 版说明](docs/windows.md)：Windows 端差异、后台输入方式与测试方法

## 参与开发

需要 Xcode 26 及以上命令行工具与 Go。

```bash
make build      # 编译开发版
make test       # 运行单元测试
make install    # 编译并安装 UCU.app 到“应用程序”
```

更多说明见 [CONTRIBUTING.zh-CN.md](CONTRIBUTING.zh-CN.md)。

## 致谢

UCU 借鉴了 [mac-computer-use](https://github.com/iamngoni/mac-computer-use)、[Cua Driver](https://github.com/trycua/cua)、[computer-use-mcp](https://github.com/minghinmatthewlam/computer-use-mcp) 与 [yabai](https://github.com/koekeishiya/yabai) 的做法，许可说明见 [THIRD_PARTY_NOTICES.zh-CN.md](THIRD_PARTY_NOTICES.zh-CN.md)。

## 许可证

代码采用 [MIT 许可证](LICENSE)。
