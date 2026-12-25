# MoonAGY

A local gateway (`127.0.0.1:24180`) and Antigravity plugin by [moonio.vn](https://moonio.vn) for running your own API keys, local LLMs (Ollama, LM Studio, vLLM, llama.cpp), and ChatGPT Subscription accounts directly inside Antigravity App 2.0, IDE, and CLI.

| Overview | Models | Settings |
| :---: | :---: | :---: |
| <img src="./docs/images/moonagy-overview.png" alt="MoonAGY Overview tab in Antigravity IDE" width="260" /> | <img src="./docs/images/moonagy-models.png" alt="MoonAGY Models tab in Antigravity IDE" width="260" /> | <img src="./docs/images/moonagy-settings.png" alt="MoonAGY Settings tab with Google Search AI Mode Browser Bridge" width="260" /> |

## Account Safety

- **No binary patches:** Official Antigravity binaries are untouched.
- **No OAuth extraction:** Never reads or exports Google OAuth tokens; native models pass straight through.
- **Local-only:** Traffic stays on `127.0.0.1:24180` with `0600` credential storage and `.moonagy.bak` backups ([Antigravity Terms](https://antigravity.google/terms/)).

## Install

**Windows (PowerShell, Go 1.26+ & Node.js):**

```powershell
git clone https://github.com/tatv-dev/MoonAGY.git
cd MoonAGY
powershell -ExecutionPolicy Bypass -File .\scripts\build-and-install.ps1
```

**Linux / macOS (Go 1.26+):**

```bash
git clone https://github.com/tatv-dev/MoonAGY.git && cd MoonAGY/gateway
./install.sh   # or: make setup
```

## Connect Providers

- **IDE Extension (`Overview` / `Models` / `Settings`):** Sign in with ChatGPT, add Claude/Gemini API keys, detect local LLMs, toggle/test models, and configure custom presets.
- **MoonAGY Studio:** Open the sidecar panel -> **Connect** to add providers, auto-detect local servers, or manage ChatGPT OAuth pools; toggle models in **Models** and inspect stats in **Usage**.
- **CLI:**

```bash
moonagy detect-local --add --sync
moonagy add-provider --preset openrouter --api-key-env OPENROUTER_API_KEY --model anthropic/claude-sonnet-5.6 --sync
moonagy chatgpt login && moonagy chatgpt models --add --sync
```

### Cloud preset defaults (2026-12-25)

Omit `--model` or leave Model ID blank in the IDE to use the preset. Existing configurations are not migrated. Account access and pricing vary; ChatGPT login and local detection use discovered models.

| Preset | Default model |
|---|---|
| `anthropic` | `claude-sonnet-5-6` |
| `openai` | `gpt-6.3-astra` |
| `openai-responses` | `gpt-6.3-astra` |
| `chatgpt` | `gpt-6.3-astra` |
| `flyrouter` | `deepseek-v4.1-flash-1214-free` |
| `openrouter` | `anthropic/claude-sonnet-5.6` |
| `deepseek` | `deepseek-flash` |
| `deepseek-v4` | `deepseek-v4-pro` |
| `groq` | `openai/gpt-oss-120b` |
| `together` | `deepseek-ai/DeepSeek-V4.1-Flash-1214` |
| `fireworks` | `accounts/fireworks/models/deepseek-v4p1-flash-1214` |
| `gemini` | `gemini-helium` |
| `qwen` | `qwen4-max` |
| `zai` | `glm-5.4` |
| `kimi` | `kimi-k3.1-pro` |

### Custom APIs and FlyRouter

In Settings, choose **FlyRouter** or **Custom**. For Custom, enter a unique name, format and HTTPS base URL, or paste a literal POST example under **Import cURL**. Parse & Fill reads the URL, Bearer or x-api-key header and JSON model locally; it never executes shell commands or replays messages. Review the destination before testing or saving. Use a distinct name for each endpoint.

Fetch Models and check one or more IDs, or enter comma-separated IDs manually. Tests use the first model and can incur charges. An alias applies to a single model. Add & Sync saves the provider and restarts the gateway.

CLI: `moonagy add-provider --preset flyrouter --api-key-env FLYROUTER_API_KEY --sync`

## Google Search AI Mode (Browser Bridge)

1. In the **MoonAGY** sidebar -> **Overview** -> **Google Search AI Mode** -> click **Add Model to Picker**.
2. Open **Settings** -> **Google Search AI Mode · Browser Bridge** to set the loopback CDP URL (default `http://127.0.0.1:9222`; use `9333` if your main Chrome already uses `9222`), background tab mode, and read-only emulated tools (`read_file`, `list_directory`).
3. Choose either browser mode:
   - **Dedicated Profile (no Allow prompt, supports headless):** Click **Launch Chrome (Login)** to sign in to Google once in MoonAGY's isolated Chrome profile, then click **Run Headless** anytime for silent background execution.
   - **Existing Chrome (persistent CDP session):** Enable **Allow remote debugging for this browser instance** at `chrome://inspect/#remote-debugging` and click **Check Chrome** (MoonAGY reuses one WebSocket session so Chrome only asks once per session).

> **Security:** Only enable Chrome Remote Debugging while testing and turn it off afterward. Browser Bridge does not bypass anti-bot or CAPTCHA checks.

## CLI Commands

| Command | Purpose |
|---|---|
| `moonagy serve [--port 24180] [--config path]` | Run the local gateway (`127.0.0.1:24180`) |
| `moonagy add-provider [flags]` | Add or update a provider and models |
| `moonagy detect-local [--add] [--sync] [--json]` | Scan localhost for Ollama, LM Studio, vLLM, and llama.cpp |
| `moonagy test-tools --provider <id> [--model <id>]` | Verify tool-calling compatibility |
| `moonagy chatgpt <login\|import-codex\|status\|models\|pool\|enable\|disable\|reset-cooldown\|use\|logout>` | Manage ChatGPT OAuth accounts, pool rotation, and models |
| `moonagy search-ai <add\|remove\|launch\|status> [--cdp-url ...] [--headless] [--sync]` | Configure Google Search AI Mode Browser Bridge & Chrome profile |
| `moonagy agy [--model <alias>] [agy args...]` | Launch an isolated `agy` CLI session routed via MoonAGY |
| `moonagy sync-antigravity [--remove] [--unlock-orchestrator]` | Sync models across App 2.0, IDE, and CLI |
| `moonagy status` / `doctor [--json]` | Inspect gateway health and upstream probes |
| `moonagy install [--sync] [--unlock-orchestrator]` / `uninstall [--keep-settings] [--purge]` | Install or remove background service and integrations |
| `moonagy install-plugin [--source ./plugin]` | Install MoonAGY Studio plugin (Sidecar UI, MCP, Rules, Skill) |
| `moonagy mcp` | Run stdio MCP telemetry server for Antigravity |

## Optional Orchestrator Support

Run `moonagy sync-antigravity --unlock-orchestrator` (or enable **Unlock Orchestrator mode** in MoonAGY Studio -> *Advanced*) and restart Antigravity to use MoonAGY models as default Orchestrator and Executor. Disable with `--unlock-orchestrator=false`.

## Architecture

```mermaid
flowchart LR
    subgraph clients["Clients"]
        direction TB
        agy["Antigravity App / IDE / CLI"]
        ui["MoonAGY Extension & Studio"]
    end

    subgraph gateway["MoonAGY Gateway · 127.0.0.1:24180"]
        direction TB
        api["Inbound HTTP & Admin API"]
        core["Router · Guardrails · Config Vault"]
        bridge["Protocol & Text Tool Bridge"]
        api --> core --> bridge
    end

    subgraph providers["Providers & Bridges"]
        direction TB
        cloud["Cloud APIs & ChatGPT Pool"]
        local["Local LLMs · Ollama / LM Studio"]
        searchai["Google Search AI Mode · Browser Bridge"]
        native["Native Antigravity Models"]
    end

    agy -->|"Gemini wire"| api
    ui -->|"Admin REST"| api

    bridge -->|"HTTPS + SSRF guard"| cloud
    bridge -->|"Local HTTP"| local
    bridge -->|"Chrome CDP · 127.0.0.1:9222"| searchai
    api -.->|"OAuth passthrough"| native

    classDef client fill:#1e293b,stroke:#475569,color:#f8fafc
    classDef core fill:#0f4c5c,stroke:#0891b2,color:#ffffff
    classDef provider fill:#14532d,stroke:#22c55e,color:#f0fdf4
    classDef search fill:#3b2f13,stroke:#eab308,color:#fefce8
    classDef native fill:#334155,stroke:#94a3b8,color:#f1f5f9

    class agy,ui client
    class api,core,bridge core
    class cloud,local provider
    class searchai search
    class native native

    style clients fill:none,stroke:#475569,stroke-width:1.5px
    style gateway fill:none,stroke:#0891b2,stroke-width:1.5px
    style providers fill:none,stroke:#475569,stroke-width:1.5px
```

## Author

- **Author & maintainer:** [moonio.vn](https://moonio.vn/) (https://moonio.vn/agy-tool)
