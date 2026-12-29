<div align="center">
  <img src="docs/icon.png" alt="orchestrator" width="128">
  <h3><b>orchestrator</b></h3>
  <p>One desktop window for every coding-agent thread you run</p>
  <p>
    <a href="https://github.com/nednella/orchestrator/releases/latest"><img src="https://img.shields.io/github/v/release/nednella/orchestrator?style=flat-square&color=a78bfa" alt="Latest release"></a>
    <img src="https://img.shields.io/badge/macOS-Apple%20silicon-191d25?style=flat-square&logo=apple" alt="macOS on Apple silicon">
  </p>
</div>

<br>

![orchestrator](docs/screenshot.png)

<br>

## Install

You need a Mac with Apple silicon, [Claude Code](https://docs.claude.com/en/docs/claude-code), [tmux](https://github.com/tmux/tmux) and the [GitHub CLI](https://cli.github.com) 2.99 or later, logged in.

A thread can also run on OpenAI's [Codex](https://github.com/openai/codex) or Google's Antigravity: put `codex` or `agy` on your PATH and sign in with it, and its models show in the model menu.

Then run:

```sh
curl -fsSL https://raw.githubusercontent.com/nednella/orchestrator/main/install.sh | bash
```

The install script verifies the download and lists any required software that's missing. No `sudo` required.

You get:

- `~/Applications/orchestrator.app`
- [agent-browser](https://github.com/vercel-labs/agent-browser), inside the app, which agents drive their browser with
- `~/Applications/Google Chrome for Testing.app`, the browser agents drive (kept as it is if you already have it)
