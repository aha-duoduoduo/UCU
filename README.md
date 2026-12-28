<p align="center">
  <img src="docs/images/banner.webp" width="860" alt="UCU: an agent cursor, with the marks of Claude Code, Codex, Cursor, Pi, and Antigravity">
</p>

<h1 align="center">UCU</h1>

<p align="center">
  You See You 🌚
</p>

<p align="center">
  <b>Background computer use for Mac and Windows, shared by every agent.</b>
</p>

<p align="center">
  <a href="https://github.com/aha-duoduoduo/UCU/releases/latest"><img src="https://img.shields.io/badge/download-Mac%20%7C%20Windows-0A84FF" alt="Download for Mac or Windows"></a>
  <img src="https://img.shields.io/badge/macOS-14%2B%20Apple%20silicon-111111?logo=apple" alt="macOS 14 or later on Apple silicon">
  <img src="https://img.shields.io/badge/Windows-11%2064--bit-555555" alt="Windows 11 64-bit">
  <img src="https://img.shields.io/badge/MCP-server-6E56CF" alt="MCP server">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2EA44F" alt="MIT License"></a>
</p>

<p align="center">
  <a href="https://ucu.orzen.app">Website</a> · English · <a href="README.zh-CN.md">简体中文</a>
</p>

<br>

<h3 align="center">UCU is another computer-use tool (maybe a better one)</h3>

<p align="center">
  One set of background computer use and approvals for every agent—and computer use for agents that have none<br>
  Faster, with fewer tokens<br>
  Better permission approvals, and tighter integration with ADEs like <a href="https://github.com/aha-duoduoduo/OrZen">OrZen</a>
</p>

<br>

<p align="center">
  <img src="docs/images/hero.png" width="880" alt="Two agents working in the background at once, in TextEdit and Calculator, each with its own cursor; the menu bar panel lists them">
</p>

<br>

- **Approval by app and website**: UCU asks before first use, and every agent shares the same approval configuration.
- **Answer Mac system prompts remotely**: Forward macOS permission prompts and administrator password dialogs to a connected app (such as [OrZen](https://github.com/aha-duoduoduo/OrZen)), so you can approve or enter passwords away from your computer.
- **Background operation wherever possible**: Keeps your active window in front and leaves your mouse, keyboard focus, and clipboard alone whenever possible.
- **Cover the screen when you step away**: Turn on Cover Mode to black out your displays while agents keep working behind the cover.

## Why UCU

- **Unified experience**: More Harnesses keep showing up—some come with Computer Use, some don't, and some only offer it in their Desktop app rather than their CLI. Others control desktop apps without a browser extension, so capabilities vary wildly.
- **Unified permissions**: Each Harness asks for and manages app and website access separately, so switching Harnesses means reconfiguring and re-approving permissions all over again.
- **Real mouse support for hover and more**: Most Computer Use tools avoid taking over your mouse, yet actions such as hover testing require a real pointer to trigger.
- **Handling Mac system prompts**: When agents run unattended on a Mac, a single administrator password dialog or privacy prompt leaves the entire task stuck waiting. Through UCU's interface, an ADE (such as [OrZen](https://github.com/aha-duoduoduo/OrZen)) lets you approve prompts or enter passwords without remote desktop.
- **Multiple agents at once**: When running several tasks in parallel, many Computer Use tools only let one agent use the computer at a time.

## Contents

- [Quick Start](#quick-start)
- [Benchmarks](#benchmarks)
- [Approvals by App and Website](#approvals-by-app-and-website)
- [Remote Mac System Prompts](#remote-mac-system-prompts)
- [Cover Mode](#cover-mode)
- [Background Operation](#background-operation)
- [Safety and Privacy](#safety-and-privacy)
- [Documentation](#documentation) · [Development](#development) · [Acknowledgements](#acknowledgements) · [License](#license)

## Quick Start

### 0. System Requirements

- **Mac**: Requires **Apple silicon** and **macOS 14 or later**.
- **Windows**: Requires **Windows 11 (64-bit Intel or AMD processor)**.

### 1. Download and Install

Download and install the release for your system from [Releases](https://github.com/aha-duoduoduo/UCU/releases/latest).

### 2. Grant System Permissions (Mac only)

Open the UCU window and follow the prompts to allow **Accessibility**, **Screen & System Audio Recording**, and **Input Monitoring**.

### 3. Connect Your Agents

Find the agents you use in the UCU window (supports Claude Code, Codex, Antigravity, Pi) and click **Connect**.

For other MCP clients, see [Connecting agents](docs/reference.md#connecting-agents).

### 4. Install the Browser Extension (Recommended)

For better control over your signed-in browser, **install** the browser extension.

It loads via the browser's developer mode; manual steps are in [Installing the extension](docs/reference.md#installing-the-extension).

## Benchmarks

10 everyday desktop and web tasks each on Mac and Windows, 3 runs per task (30 runs per group), with all UI actions performed through the tested tool. Lower is better for time, tokens read, and foreground time.

### Codex (GPT-6.1 Terra · Medium reasoning)

<table>
  <thead>
    <tr>
      <th align="left">Platform</th>
      <th align="left">Tool</th>
      <th align="right">Completed</th>
      <th align="right">Avg. Time / Task</th>
      <th align="right">Avg. Tokens Read (incl. cache)</th>
      <th align="right">Total Foreground</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td rowspan="2"><b>Mac</b></td>
      <td><b>UCU</b></td>
      <td align="right">27 / 30</td>
      <td align="right"><b>26.6s</b> <code>-25%</code></td>
      <td align="right"><b>209K</b> <code>-30%</code></td>
      <td align="right"><b>2s</b> <code>-97%</code></td>
    </tr>
    <tr>
      <td>Codex built-in</td>
      <td align="right">27 / 30</td>
      <td align="right">35.7s</td>
      <td align="right">298K</td>
      <td align="right">73s</td>
    </tr>
    <tr>
      <td rowspan="2"><b>Windows</b></td>
      <td><b>UCU</b></td>
      <td align="right"><b>28 / 30</b></td>
      <td align="right"><b>36.9s</b> <code>-32%</code></td>
      <td align="right"><b>247K</b> <code>-43%</code></td>
      <td align="right"><b>238s</b> <code>-77%</code></td>
    </tr>
    <tr>
      <td>Codex built-in</td>
      <td align="right">17 / 30</td>
      <td align="right">54.5s</td>
      <td align="right">430K</td>
      <td align="right">1,023s</td>
    </tr>
  </tbody>
</table>

### Pi (DeepSeek V4.1 Flash · Max reasoning)

<table>
  <thead>
    <tr>
      <th align="left">Platform</th>
      <th align="left">Tool</th>
      <th align="right">Completed</th>
      <th align="right">Avg. Time / Task</th>
      <th align="right">Avg. Tokens Read (incl. cache)</th>
      <th align="right">Total Foreground</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td rowspan="2"><b>Mac</b></td>
      <td><b>UCU</b></td>
      <td align="right">30 / 30</td>
      <td align="right"><b>73.5s</b> <code>-73%</code></td>
      <td align="right"><b>437K</b> <code>-79%</code></td>
      <td align="right"><b>93s</b> <code>-93%</code></td>
    </tr>
    <tr>
      <td>Cua</td>
      <td align="right">30 / 30</td>
      <td align="right">272.1s</td>
      <td align="right">2,069K</td>
      <td align="right">1,355s</td>
    </tr>
    <tr>
      <td rowspan="2"><b>Windows</b></td>
      <td><b>UCU</b></td>
      <td align="right">29 / 30</td>
      <td align="right"><b>92.8s</b> <code>-69%</code></td>
      <td align="right"><b>638K</b> <code>-73%</code></td>
      <td align="right"><b>817s</b> <code>-83%</code></td>
    </tr>
    <tr>
      <td>Cua</td>
      <td align="right">27 / 30</td>
      <td align="right">297.8s</td>
      <td align="right">2,328K</td>
      <td align="right">4,753s</td>
    </tr>
  </tbody>
</table>

<details>
<summary>View test rules and the 10 tasks</summary>

- **Rules**: Opening, editing, saving, exporting, printing, and changing settings all had to be done in the UI through the tested tool—bypassing via CLI counted as a failure. Wrong results, errors, or exceeding 10 minutes counted as failures; access prompts were auto-approved.
- **The 10 tasks**: Organize the Downloads folder, add a total row in a spreadsheet and save, edit a document and export to PDF, change a system setting, send two messages to a specific contact in a chat app, read an email then create a calendar event and reply, fill out an expense report on a web page from three receipts, locate and process a specific refund in a 405-item scrolling list, compare quotes from three vendors and write a memo, and sign up for an event on a web page (first session full).
- **Versions**: Codex CLI 0.179.0, Pi 1.10.0, and a pre-0.5.0 test build of UCU. Tools are compared within each agent only, not across models.

</details>

## Approvals by App and Website

<p align="center">
  <img src="docs/images/window.png" width="420" alt="The UCU window: agents working now, permissions, controls, and separate lists for apps and websites">
</p>

- **Ask before first use**: Before an agent views or operates any app or website for the first time, UCU shows an approval banner. Allow for this session, deny, or set Always Allow or Always Deny.
- **One shared list for every agent**: App and website rules apply across all connected agents, and denials always win—a denied app or website stays blocked regardless of which agent asks.
- **Warnings before risky actions**: Deleting, sending, and buying start a countdown you can cancel; payment pages require your explicit approval.
- **Pause all agents anytime**: Check which agents are operating which apps from the menu bar or system tray, or press `Esc` three times to pause every agent immediately.

<p align="center">
  <img src="docs/images/banner-approve.png" width="420" alt="The approval banner: an agent asks to operate an app">
  &nbsp;
  <img src="docs/images/popover.png" width="286" alt="The menu bar panel: active agents and pause toggle">
</p>

## Remote Mac System Prompts

<p align="center">
  <img src="docs/images/system-dialog.png" width="760" alt="A system password prompt on the Mac, forwarded by UCU and answered from a phone">
</p>

- **Forward system dialogs off your Mac**: Yes, you can approve macOS privacy prompts or enter your Mac password right from your phone (Mac only for now).
- **Password prompts and auto-fill**: For programs that repeatedly ask for your password, choose Always Allow to auto-fill from your local keychain; you can remove rules anytime in the UCU window.
- **Open interface**: The prompt-forwarding [interface](docs/requests.md) is open to any app. [OrZen](https://github.com/aha-duoduoduo/OrZen), by the same author, already connects and lets you confirm and respond with Face ID on an iPhone.

## Cover Mode

- **Black out the screen while agents keep working**: Locking the system stops agents from operating. Turn on Cover Mode from the menu bar or system tray to cover every display in black—showing only the time and the icons of agents that have used UCU—while agents keep working behind the cover and the computer stays awake without starting the screen saver.
- **Touch the keyboard or mouse to lock immediately**: Once active, any keyboard input, mouse movement, or display plug/unplug locks the computer at once and stops all agents, requiring your password to return to the desktop.

## Background Operation

Clicking in the background, working in browser tabs, and running multi-step sequences are basic capabilities any computer-use tool should have—UCU simply tries to make them faster and use fewer tokens.

<p align="center">
  <img src="docs/images/demo.gif" width="860" alt="Screen recording: an agent working in Mac apps in the background">
</p>

- **Stay uninterrupted**: Keeps your active window in front and leaves your mouse, keyboard focus, and clipboard alone; on Mac, windows on other desktops or behind full-screen apps work as well.
- **A cursor for each agent**: Every agent gets its own virtual cursor showing where it is clicking or typing, and multiple agents can work in different apps at the same time.
- **Multi-step sequences in one go**: When filling forms or processing rows of data, agents can hand UCU an entire sequence to execute continuously.
- **Use your own browser**: With the extension installed, agents open and operate tabs in the background inside your signed-in browser, limited to websites you allow.

For hover menus, hover tests, and the few apps or controls that only accept real input, UCU waits until you stop interacting, borrows the mouse and keyboard briefly, and restores everything right after.

## Safety and Privacy

- **Your approval first**: Agents need your permission to view or operate any app or website, and you can revoke it anytime.
- **Your passwords stay yours**: Sign-ins and two-factor authentication are always completed by you. A Mac system password is stored in your keychain only if you choose Always Allow.
- **Stops when locked**: Nothing runs while the screen is locked or the display sleeps. Stepping away for a while? Use cover mode.
- **Data stays local**: No account, no server, no telemetry; the action log never records typed text.

## Documentation

- [Reference](docs/reference.md): connecting agents, tools, the command line, settings, the browser extension, and known limitations
- [How it works](docs/how-it-works.md): architecture and background operation details
- [System prompt relay interface](docs/requests.md) (in Chinese): connecting apps to answer UCU approvals and Mac system dialogs
- [Windows](docs/windows.md) (in Chinese): Windows differences, background input, and testing

## Development

Requires Xcode 26 or later command line tools and Go.

```bash
make build      # build development binary
make test       # run unit tests
make install    # build and install UCU.app to Applications
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for more details.

## Acknowledgements

UCU builds on techniques from [mac-computer-use](https://github.com/iamngoni/mac-computer-use), [Cua Driver](https://github.com/trycua/cua), [computer-use-mcp](https://github.com/minghinmatthewlam/computer-use-mcp), and [yabai](https://github.com/koekeishiya/yabai). License notices are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

Code is licensed under the [MIT License](LICENSE).
