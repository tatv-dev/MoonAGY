# MoonAGY

A local gateway (`127.0.0.1:24180`) and Antigravity plugin by [moonio.vn](https://moonio.vn) for running your own API keys, local LLMs (Ollama, LM Studio, vLLM, llama.cpp), and ChatGPT Subscription accounts directly inside Antigravity App 2.0, IDE, and CLI.

| MoonAGY Panel in Antigravity IDE | Model Picker with MoonAGY Models |
| :---: | :---: |
| <img src="./docs/images/moonagy-panel.png" alt="MoonAGY panel in Antigravity IDE (account emails redacted)" width="360" /> | <img src="./docs/images/moonagy-model-picker.png" alt="Antigravity model picker showing MoonAGY custom models" width="320" /> |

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
moonagy add-provider --preset openrouter --api-key-env OPENROUTER_API_KEY --model anthropic/claude-sonnet-4.5 --sync
moonagy chatgpt login && moonagy chatgpt models --add --sync
```

## Google Search AI Mode (Browser Bridge)

1. In the **MoonAGY** sidebar -> **Overview** -> **Google Search AI Mode** -> click **Add Model to Picker**.
2. Open **Settings** -> **Google Search AI Mode · Browser Bridge** to set the loopback CDP URL (default `http://127.0.0.1:9222`), background tab mode, and read-only emulated tools (`read_file`, `list_directory`).
3. In Chrome, open `chrome://inspect/#remote-debugging`, enable **Allow remote debugging for this browser instance**, and click **Check Chrome**.

> **Security:** Only enable Chrome Remote Debugging while testing and turn it off afterward. Browser Bridge does not bypass anti-bot or CAPTCHA checks.

## CLI Commands

| Command | Purpose |
|---|---|
| `moonagy serve` | Run the local gateway (`127.0.0.1:24180`) |
| `moonagy add-provider [flags]` | Add or update a provider and models |
| `moonagy detect-local [--add] [--sync]` | Scan localhost for Ollama, LM Studio, vLLM, and llama.cpp |
| `moonagy test-tools --provider <id>` | Verify tool-calling compatibility |
| `moonagy chatgpt <login\|status\|models\|use\|logout>` | Manage ChatGPT OAuth accounts and pool rotation |
| `moonagy sync-antigravity [--remove] [--unlock-orchestrator]` | Sync models across App 2.0, IDE, and CLI |
| `moonagy status` / `doctor [--json]` | Inspect gateway health and upstream probes |
| `moonagy install` / `uninstall [--purge]` | Install or remove background service and integrations |

## Optional Orchestrator Support

Run `moonagy sync-antigravity --unlock-orchestrator` (or enable **Unlock Orchestrator mode** in MoonAGY Studio -> *Advanced*) and restart Antigravity to use MoonAGY models as default Orchestrator and Executor. Disable with `--unlock-orchestrator=false`.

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

1. Fork the repository and branch from `main`.
2. Run `go vet ./... && go test -race ./...` in `gateway/` before opening a PR.
3. For provider issues, attach redacted output from `moonagy doctor --json`.

## Author

- **Author & maintainer:** [moonio.vn](https://moonio.vn) (`https://moonio.vn/moonagy`)
