# moonagy

MoonAGY is a local gateway by [moonio.vn](https://moonio.vn) for using your API keys, local models, or ChatGPT account in Antigravity.

| MoonAGY Panel in Antigravity IDE | Model Picker with MoonAGY Models |
| :---: | :---: |
| <img src="./docs/images/moonagy-1panel.png" alt="MoonAGY panel in Antigravity IDE (account emails redacted)" width="360" /> | <img src="./docs/images/moonagy-model-picker.png" alt="Antigravity model picker showing MoonAGY custom models" width="320" /> |

## Account safety and Antigravity Terms

MoonAGY does not modify Antigravity binaries or access your Google OAuth tokens. See the [Antigravity Terms](https://antigravity.google/terms/).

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

### Using the CLI

```bash
moonagy detect-local --add --sync
moonagy add-provider --preset openrouter --api-key-env OPENROUTER_API_KEY --model anthropic/claude-sonnet-4.5 --sync
```

## CLI commands

- `moonagy serve` starts the gateway.
- `moonagy doctor` checks gateway and provider health.
- `moonagy test-tools --provider <id>` checks tool calling.

## Optional MoonAGY Orchestrator support

Run `moonagy sync-antigravity --unlock-orchestrator` and restart Antigravity to use MoonAGY models as the default orchestrator and executor. Use `--unlock-orchestrator=false` to disable.

## Architecture

```mermaid
flowchart LR
    A["Antigravity App 2.0 / IDE / CLI"] -->|"Gemini wire"| B["moonagy (127.0.0.1:24180)"]
    A -->|"CloudCode / AICode"| C["Catalog + Orchestrator & Executor Roles"]
    B --> D["Guardrails + Smart Router"]
    D --> E["Protocol Translator + ReplayCache\n(Anthropic / OpenAI Chat / Responses)"]
    E -->|"HTTPS + SSRF guard"| F["Your API Keys / Local LLMs / ChatGPT Pool"]
    C -.->|"Direct OAuth passthrough"| G["Native Google / Claude / GPT"]
    B --> H["MoonAGY Studio (Models · Usage · Connect · More) + MCP"]
```

## Contributing

Bug reports, provider presets, protocol fixes, and UI improvements are welcome:

1. Fork the repository and create a branch from `main`.
2. Run `make sync-plugin && go vet ./... && go test -race ./...` before opening a pull request.
3. Keep pull requests focused and include tests for protocol, auth, or sync changes.

If you hit an issue with a specific provider or Antigravity version, open an issue with the output of `moonagy doctor --json` (it masks all API keys and tokens).

## Author

- **Author & maintainer:** [moonio.vn](https://moonio.vn) (`https://moonio.vn/moonagy`)