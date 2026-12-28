<p align="center">
  <img src="docs/images/banner.webp" width="860" alt="UCU: an agent cursor, with the marks of Claude Code, Codex, Cursor, Pi and Antigravity">
</p>

<h1 align="center">UCU</h1>

<p align="center">
  <b>Background computer use for Mac and Windows, shared by every agent you use.</b>
</p>

<p align="center">
  <a href="https://github.com/aha-duoduoduo/UCU/releases/latest"><img src="https://img.shields.io/badge/download-Mac%20%7C%20Windows-0A84FF" alt="Download"></a>
  <img src="https://img.shields.io/badge/macOS-14%2B-111111?logo=apple" alt="macOS 14+">
  <img src="https://img.shields.io/badge/Apple%20silicon-required-555555" alt="Apple silicon">
  <img src="https://img.shields.io/badge/MCP-server-6E56CF" alt="MCP server">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2EA44F" alt="MIT license"></a>
</p>

<p align="center">
  English · <a href="README.zh-CN.md">简体中文</a>
</p>

UCU (Universal Computer Use) is another computer-use tool, for Mac and Windows. Claude Code, Codex, Cursor, Pi, Antigravity and other agents that support MCP can use it to operate apps in the background, without taking over your mouse or keyboard.

It has two aims: one set of computer-use tools and approvals for every agent, and computer use for agents that have none of their own.

## Approvals you can see at a glance

<p align="center">
  <img src="docs/images/window.png" width="420" alt="The UCU window: agents working now, permissions, controls, and the apps and websites on separate lists">
</p>

- **Approval by app and website.** UCU asks before first use. Allow it for this session, or always allow or always deny it.
- **One list for every agent.** An app you denied stays denied, whichever agent asks.
- **Pause at any time.** The menu bar or system tray shows who is working in which app. Press Esc three times to pause them all.
- **A warning before risky actions.** Deleting, sending and buying start a countdown you can cancel. Payments need your explicit approval.

<p align="center">
  <img src="docs/images/banner-approve.png" width="420" alt="The approval banner: an agent asks to use an app">
  &nbsp;
  <img src="docs/images/popover.png" width="286" alt="The menu bar panel: agents working now and Pause All Agents">
</p>

## System prompts, answered from anywhere

Agents working on a Mac are often stopped by an administrator password dialog or a privacy prompt. UCU can forward these to an app you connect, so you can answer them away from the Mac.

<p align="center">
  <img src="docs/images/system-dialog.png" width="760" alt="A system password prompt on the Mac, forwarded by UCU and answered from a phone">
</p>

The [interface](docs/requests.md) is open to any app. [OrZen](https://github.com/aha-duoduoduo/OrZen), by the same author, already connects and lets you answer on an iPhone.

## Background operation

<p align="center">
  <img src="docs/images/demo.gif" width="860" alt="Screen recording: an agent working in Mac apps in the background">
</p>

- **No interruptions.** The window you are using stays in front, and your pointer, keyboard focus and clipboard are left alone. Windows on other desktops work too.
- **Visible.** Each agent has its own cursor, showing where it is working.
- **Many steps at once.** Agents can hand UCU a whole form or list to work through in one go.
- **Your own browser.** With the extension, agents work in your signed-in browser, only on websites you allow.

<p align="center">
  <img src="docs/images/hero.png" width="860" alt="Two agents working in the background at once, in TextEdit and Calculator, each with its own cursor; the menu bar panel lists them">
</p>

A few apps and effects accept only real input. UCU waits until you pause, borrows the mouse and keyboard briefly, then puts everything back.

## Installation

1. **Download.** The [Mac version](https://github.com/aha-duoduoduo/UCU/releases/latest) needs macOS 14 or later on Apple silicon. The [Windows version](https://github.com/aha-duoduoduo/UCU/releases/latest) needs Windows 11 on a 64-bit Intel or AMD processor. The Windows installer is unsigned: when Windows warns you, choose **More info**, then **Run anyway**.
2. **Grant permissions.** On Mac, follow the UCU window to turn on Accessibility, Screen Recording and Input Monitoring.
3. **Connect an agent.** Click **Connect** beside it in the UCU window. [Other clients](docs/reference.md#connecting-agents)
4. **Install the browser extension (optional).** Click **Install** under **Controls** in the UCU window. [Install by hand](docs/reference.md#installing-the-extension)

The Mac version updates itself; the Windows version tells you when there is a new release.

## Safety and privacy

- **Your approval first.** Agents need it to see or operate any app or website, and you can withdraw it at any time.
- **Your passwords stay yours.** You complete sign-ins and two-factor codes yourself. A Mac system password is saved, in your keychain, only if you choose Always Allow.
- **Stops when locked.** Nothing is done while the screen is locked or the display sleeps. Stepping away for a while? Use cover mode.
- **Data stays on your computer.** No account, no server, no telemetry. The log does not keep typed text.

## Documentation

- [Reference](docs/reference.md): connecting agents, tools, the command line, settings, the browser extension, known limitations
- [How it works](docs/how-it-works.md)
- [Windows](docs/windows.md) (in Chinese)
- [Contributing](CONTRIBUTING.md)

## Acknowledgements

UCU builds on techniques from [mac-computer-use](https://github.com/iamngoni/mac-computer-use), [Cua Driver](https://github.com/trycua/cua), [computer-use-mcp](https://github.com/minghinmatthewlam/computer-use-mcp) and [yabai](https://github.com/koekeishiya/yabai). Their licenses are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

[MIT](LICENSE)
