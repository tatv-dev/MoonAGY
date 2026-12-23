
# moonagy
A local gateway and Antigravity sidecar plugin by [moonio.vn](https://moonio.vn) that lets you run your own API keys, local LLMs (Ollama, LM Studio, vLLM, llama.cpp), and ChatGPT Subscription accounts (Free, Plus, or Pro) directly inside the official Google Antigravity App 2.0, IDE, and CLI.

Your custom models show up next to native Gemini and Claude models in the model picker, in both Orchestrator and Executor settings, and inside `/swarm`. Nothing in the Antigravity binary is patched, and everything stays on `127.0.0.1:24180`.

| MoonAGY Panel in Antigravity IDE | Model Picker with MoonAGY Models |
| :---: | :---: |
| <img src="./docs/images/moonagy-panel.png" alt="MoonAGY panel in Antigravity IDE (account emails redacted)" width="360" /> | <img src="./docs/images/moonagy-model-picker.png" alt="Antigravity model picker showing MoonAGY custom models" width="320" /> |

## Account safety and Antigravity Terms

People ask about account risk before installing anything that talks to Antigravity, so here is where `moonagy` stands relative to Google Antigravity's official Additional Terms of Service ([antigravity.google/terms](https://antigravity.google/terms/)).

Section 6 of those terms covers Acceptable Use, Abuse, and Third-Party Wrappers. It bans external tools that extract or piggyback on Antigravity's Google OAuth tokens and quota from outside the official client. Google also notes that enforcement under Antigravity's terms is scoped to Antigravity / Gemini CLI / Code Assist access and does not touch your broader Google Account (Gmail, Drive, Photos, etc.).

`moonagy` runs in the opposite direction:

- You stay inside the official Antigravity App 2.0, IDE, or CLI. `Antigravity.app`, `app.asar`, and `language_server` are never modified, so official updates keep working normally.
- `moonagy` never reads, stores, or exports your Google OAuth tokens. Native Gemini and Claude requests go straight through with your normal Antigravity session.
- Instead of pulling Google quota out, `moonagy` brings your own external models in (your API keys, local GPUs, or your own ChatGPT accounts), which takes load off your Google quota.
- All traffic between Antigravity and `moonagy` stays on loopback (`127.0.0.1:24180`). Credentials live in a `0600` local file, prompt contents are never logged to disk, and `moonagy uninstall` reverts every setting using the `.moonagy.bak` backups created on install.

## What it supports

- Translates Antigravity's Gemini wire format to Anthropic Messages (`/v1/messages` with sliding prompt-cache breakpoints and adaptive thinking), OpenAI Chat Completions (`/v1/chat/completions`), and OpenAI Responses API (`/v1/responses`).
- Manages a multi-account ChatGPT Subscription pool via Codex OAuth (works on Free, Plus, and Pro) or `~/.codex/auth.json` import. Supports Fill-First and Round-Robin rotation with a sticky window to keep prompt caches warm, automatic cooldown on HTTP 429, and live per-account quota bars with reset countdowns.
- Exposes MoonAGY models in both Orchestrator and Executor slots (mix with native Gemini or Claude freely) and inside `/swarm`. Provider replay data stays in a bounded server-side `ReplayCache` instead of Gemini's `thoughtSignature` field, avoiding cross-model `INVALID_THOUGHT_SIGNATURE` 400 errors.
- Ships a 4-tab MoonAGY Studio sidecar (`Models`, `Usage`, `Connect`, `More`) styled from Antigravity's own host theme tokens (light and dark). Model switches in `Models` save and apply right away, and `Usage` shows per-provider requests, cache hit rate, latency, tokens, and live ChatGPT account quotas.
- Auto-detects local Ollama, LM Studio, vLLM, and llama.cpp servers, tests real tool calling (`Test tools` or `moonagy test-tools --json`), and exposes read-only MCP telemetry (`moonagy_status`, `moonagy_stats`, `moonagy_routes`).

## Install

**Windows (PowerShell, Go 1.26+ & Node.js):**

```powershell
git clone https://github.com/tatv-dev/MoonAGY.git
cd MoonAGY
powershell -ExecutionPolicy Bypass -File .\scripts\build-and-install.ps1
```

This builds `moonagy.exe` into `%LOCALAPPDATA%\moonagy\bin`, registers the Windows Startup launcher, configures the required User environment variables (`CLOUD_CODE_URL`, `GOOGLE_GEMINI_BASE_URL`, `AICODE_ENDPOINT_URL`, `GEMINI_API_KEY`), syncs Antigravity, and installs the MoonAGY IDE extension.

**Linux / macOS (Go 1.26+):**

```bash
git clone https://github.com/tatv-dev/MoonAGY.git && cd MoonAGY/gateway
./install.sh              # or: make setup
```

## Connect a provider

### Using the MoonAGY IDE Extension (Windows)

1. Open the **MoonAGY** sidebar panel inside Antigravity IDE (`Overview` tab).
2. Under **Claude (Anthropic API Key)** (right below **ChatGPT Subscription**), paste an **Anthropic Console** API key (`sk-ant-...`) and click **Add & Sync** (or **Update & Sync** to rotate the key, and **Refresh Models** to fetch new Claude models).
   - Uses the official `https://api.anthropic.com` (`anthropic-messages`) endpoint with pay-per-use Anthropic Console API billing (separate from Claude Pro/Max consumer subscriptions).
3. Use the **Models** tab to enable/disable, test, or remove individual models.

### Using MoonAGY Studio

1. Open the **MoonAGY Studio** panel inside Antigravity.
2. Go to **Connect** and pick one of:
   - **Add API provider:** choose a preset (OpenAI, OpenAI Responses, Anthropic, OpenRouter, DeepSeek, Groq, Together, Fireworks, Google AI Studio, Qwen, Z.ai/GLM, Kimi, Ollama, LM Studio), enter your Base URL and API key, then click **Fetch models** and **Test** / **Test tools**.
   - **Detect local:** scan localhost for running Ollama, LM Studio, vLLM, or llama.cpp servers.
   - **ChatGPT Sign-in:** click **+ Add account** (or **Import `~/.codex`**) and then **Fetch & add models**. Add multiple accounts if you want automatic rotation.
3. Click **Save & Apply**. Restart Antigravity only when the panel tells you on-disk settings changed.
4. Use **Models** for daily on/off toggles and **Usage** to check per-provider stats and live ChatGPT account quotas.

### Using the CLI (`--json` supported)

```bash
# Detect local Ollama / LM Studio / vLLM and sync to Antigravity
moonagy detect-local --add --sync --json

# Add an API provider without putting secrets in shell history
moonagy add-provider --preset openrouter --api-key-env OPENROUTER_API_KEY \
  --model anthropic/claude-sonnet-4.5 --sync --json

# Check tool-calling compatibility
moonagy test-tools --provider openrouter --model anthropic/claude-sonnet-4.5 --json

# Sign in with a ChatGPT account (Codex OAuth)
moonagy chatgpt login
moonagy chatgpt models --add --sync

# Verify gateway health, sync status, and live provider probes
moonagy doctor --json
```

Supported `--preset` values: `anthropic`, `openai`, `openai-responses`, `openrouter`, `deepseek`, `groq`, `together`, `fireworks`, `gemini`, `qwen`, `zai`, `kimi`, `ollama`, `lmstudio`, `chatgpt`.

## CLI commands

| Command | Purpose |
|---|---|
| `moonagy serve` | Run the local loopback gateway (`127.0.0.1:24180`) |
| `moonagy add-provider [flags]` | Add or update a provider and models non-interactively |
| `moonagy detect-local [--add] [--sync]` | Scan localhost for Ollama, LM Studio, vLLM, and llama.cpp |
| `moonagy test-tools --provider <id>` | Verify function calling against Antigravity's tool format |
| `moonagy chatgpt <login\|status\|models\|use\|logout>` | Manage ChatGPT OAuth accounts, pool rotation, and models |
| `moonagy agy [--model ...]` | Run an isolated `agy` CLI session routed through `moonagy` |
| `moonagy sync-antigravity [--remove] [--unlock-orchestrator]` | Apply or remove integration across App 2.0, IDE, and CLI; optionally unlock Orchestrator mode |
| `moonagy status` / `doctor [--json]` | Inspect live status, sync state, and upstream probe results |
| `moonagy install` / `uninstall [--purge]` | Install or remove the background service and integrations |
| `moonagy install-plugin` | Install or update the MoonAGY Studio Antigravity plugin |
| `moonagy mcp` | Start the read-only stdio MCP server (`moonagy_status`, `moonagy_stats`, `moonagy_routes`) |

## Google Search AI Mode (Browser Bridge Settings)

You can add **Google Search AI Mode** (`google-search-ai`) to Antigravity's model picker and configure the Chrome Browser Bridge from the MoonAGY IDE sidebar:

1. Open the **MoonAGY** sidebar panel -> **Overview** -> **Google Search AI Mode** -> click **Add Model to Picker**.
2. Open the **Settings** tab -> **Google Search AI Mode · Browser Bridge**:
   - **Chrome Remote Debugging URL**: Loopback endpoint (default `http://127.0.0.1:9222`; remote hosts are rejected).
   - **Open in background tab**: Keeps AI Mode sessions in a background tab.
   - **Emulate read-only tools**: Registers `read_file` and `list_directory` via MoonAGY's opt-in text tool bridge.
3. In Google Chrome, open `chrome://inspect/#remote-debugging`, enable **Allow remote debugging for this browser instance**, then click **Check Chrome** in MoonAGY Settings.

> **Security & scope:** Remote Debugging grants local browser control—only enable it while testing and turn it off afterward. Browser Bridge does not bypass Google anti-bot or CAPTCHA checks.

## Optional MoonAGY Orchestrator support

Some Antigravity account tiers do not include a native Orchestrator model entry. This optional setting adds a MoonAGY-backed Orchestrator entry so configured MoonAGY models can be used for Orchestrator and Swarm workflows. **It is off by default**; when enabled, eligible MoonAGY models are placed first in the Orchestrator/Executor role lists. Native models already available in the account remain available for explicit selection.

Enable it (pick one):

- **MoonAGY Studio**: Open *Advanced*, enable **Unlock Orchestrator mode (free tiers)**, select *Save & Apply*, then restart Antigravity.
- **CLI**: `moonagy sync-antigravity --unlock-orchestrator` (use `--unlock-orchestrator=false` to disable; also available on `moonagy install`).
- **Config**: set `antigravity.unlockOrchestrator: true` in `~/.config/moonagy/config.json`.

When enabled:

- An enabled `gemini-pro-orchestrator` entry backed by your first orchestrator-role MoonAGY model is added to the catalog, so the **Orchestrator** row appears in the model picker and *Orchestrator Settings* becomes visible.
- MoonAGY models lead the `orchestrator-model-roles` lists, so **Orchestrator Model** and **Executor Model** silently default to your MoonAGY models. No manual pinning is needed. You can still pin native or other MoonAGY models per slot in *Orchestrator Settings*.
- Requests for the placeholder name route to your orchestrator-role MoonAGY model.

When an eligible MoonAGY model is selected, inference is routed to its configured provider. `moonagy` does not read Google OAuth tokens, and MoonAGY inference does not consume Google model quota.

## Architecture

```mermaid
flowchart TD
    client["Antigravity App / IDE / CLI"] --> api
    studio["MoonAGY Studio"] -->|Settings| api
    subgraph gateway["MoonAGY Gateway - 127.0.0.1:24180"]
        api["HTTP adapter"] --> plan["Application: request planning"]
        plan --> core["Domain: routing and guardrails"]
        plan -.->|Config port| vault[("Local vault")]
        core --> wire["Protocol translation"]
    end
    wire --> cloud["Cloud APIs / ChatGPT"]
    wire --> local["Local models"]
    api -.->|Passthrough| native["Native models"]
    classDef primary fill:#164e63,stroke:#0891b2,color:#ffffff
    class plan,core primary
```

## Contributing

Bug reports, provider presets, protocol fixes, and UI improvements are welcome:

1. Fork the repository and create a branch from `main`.
2. Run `make sync-plugin && go vet ./... && go test -race ./...` before opening a pull request.
3. Keep pull requests focused and include tests for protocol, auth, or sync changes.

If you hit an issue with a specific provider or Antigravity version, open an issue with the output of `moonagy doctor --json` (it masks all API keys and tokens).

## Author

- **Author & maintainer:** [moonio.vn](https://moonio.vn) (`https://moonio.vn/moonagy`)