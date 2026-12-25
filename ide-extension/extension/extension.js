const vscode = require('vscode');
const { listGeminiChatModels } = require('./gemini_provider');
const { execFile, spawn } = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const https = require('https');
const http = require('http');
const os = require('os');
const path = require('path');
const { promisify } = require('util');
const {
  saveClaudeApiKey,
  refreshClaudeModels,
} = require('./claude_provider');
const {
  DEFAULT_SEARCH_AI_SETTINGS,
  normalizeSearchAiSettings,
  getSearchAiSummary,
  upsertSearchAiProvider,
  removeSearchAiProvider,
  checkChromeRemoteDebugging,
} = require('./search_ai_provider');

const execFileAsync = promisify(execFile);

const GATEWAY_HOST = '127.0.0.1';
const GATEWAY_PORT = 24180;
const GATEWAY = `http://${GATEWAY_HOST}:${GATEWAY_PORT}`;
const LOCAL_APPDATA = process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local');
const BIN_PATH = path.join(LOCAL_APPDATA, 'moonagy', 'bin', 'moonagy.exe');
const ENV_KEYS = ['CLOUD_CODE_URL', 'GOOGLE_GEMINI_BASE_URL', 'AICODE_ENDPOINT_URL'];

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function httpJson(urlPath, method = 'GET', bodyObj = null, timeoutMs = 4000) {
  return new Promise((resolve, reject) => {
    const payload = bodyObj !== null ? JSON.stringify(bodyObj) : null;
    const headers = { 'Content-Type': 'application/json' };
    if (payload !== null) {
      headers['Content-Length'] = Buffer.byteLength(payload);
    }
    const req = http.request(
      {
        hostname: GATEWAY_HOST,
        port: GATEWAY_PORT,
        path: urlPath,
        method,
        headers,
        timeout: timeoutMs,
      },
      (res) => {
        let raw = '';
        res.setEncoding('utf8');
        res.on('data', (chunk) => { raw += chunk; });
        res.on('end', () => {
          let data = {};
          try { data = raw ? JSON.parse(raw) : {}; } catch { data = { raw }; }
          resolve({ ok: res.statusCode >= 200 && res.statusCode < 300, status: res.statusCode, data });
        });
      },
    );
    req.on('timeout', () => req.destroy(new Error('Request timeout')));
    req.on('error', (err) => reject(err));
    if (payload !== null) req.write(payload);
    req.end();
  });
}

async function runExec(file, args, timeout = 15000, extraEnv = null) {
  try {
    const { stdout, stderr } = await execFileAsync(file, args, {
      timeout,
      windowsHide: true,
      maxBuffer: 2 * 1024 * 1024,
      env: extraEnv ? { ...process.env, ...extraEnv } : process.env,
    });
    return { ok: true, stdout: String(stdout || '').trim(), stderr: String(stderr || '').trim() };
  } catch (err) {
    return {
      ok: false,
      stdout: String(err && err.stdout ? err.stdout : '').trim(),
      stderr: String(err && err.stderr ? err.stderr : '').trim(),
      error: String(err && err.message ? err.message : err),
    };
  }
}

function verifyDeepSeekKey(apiKey) {
  return new Promise((resolve, reject) => {
    const req = https.request(
      {
        hostname: 'api.deepseek.com',
        path: '/user/balance',
        method: 'GET',
        headers: {
          Authorization: `Bearer ${apiKey}`,
          Accept: 'application/json',
        },
        timeout: 6000,
      },
      (res) => {
        let raw = '';
        res.setEncoding('utf8');
        res.on('data', (c) => { raw += c; });
        res.on('end', () => {
          if (res.statusCode === 401 || res.statusCode === 403) {
            return reject(new Error('DeepSeek API Key is invalid (HTTP ' + res.statusCode + ')'));
          }
          if (res.statusCode >= 200 && res.statusCode < 300) {
            try {
              const data = JSON.parse(raw || '{}');
              const infos = Array.isArray(data.balance_infos) ? data.balance_infos : [];
              const bal = infos.map((b) => `${b.total_balance} ${b.currency}`).filter(Boolean).join(', ');
              return resolve(bal || null);
            } catch {
              return resolve(null);
            }
          }
          resolve(null);
        });
      },
    );
    req.on('timeout', () => { req.destroy(); resolve(null); });
    req.on('error', () => resolve(null));
    req.end();
  });
}

async function fetchOverview(timeoutMs = 2500) {
  try {
    const res = await httpJson('/api/v1/overview', 'GET', null, timeoutMs);
    if (!res.ok) return { online: false, error: `HTTP ${res.status}` };
    const d = res.data || {};
    return {
      online: true,
      liveModels: Array.isArray(d.models) ? d.models : [],
      health: Array.isArray(d.health) ? d.health : [],
      inFlight: Number(d.inFlight || 0),
    };
  } catch (err) {
    return { online: false, error: String(err && err.message ? err.message : err) };
  }
}

async function fetchMaskedProviders() {
  try {
    const res = await httpJson('/api/v1/config', 'GET', null, 2500);
    if (!res.ok || !res.data) return [];
    const cfg = res.data.config || res.data;
    const providers = Array.isArray(cfg.providers) ? cfg.providers : [];
    return providers.map((p) => ({
      id: p.id || p.name || '',
      name: p.name || p.id || '',
      type: p.type || '',
      api: p.api || '',
      baseUrl: p.baseUrl || '',
      auth: p.auth || '',
      hasApiKey: Boolean(p.apiKey && String(p.apiKey).trim()),
      maskedApiKey: p.apiKey ? String(p.apiKey) : '',
      enabled: p.enabled !== false,
      models: Array.isArray(p.models)
        ? p.models.map((m) => ({
            id: m.id || '',
            label: m.label || m.name || m.id || '',
            enabled: m.enabled !== false,
          }))
        : [],
    }));
  } catch {
    return [];
  }
}

async function getDoctorSummary() {
  if (!fs.existsSync(BIN_PATH)) {
    return { binExists: false, error: `Binary not found: ${BIN_PATH}` };
  }
  const res = await runExec(BIN_PATH, ['doctor', '--json'], 12000);
  const raw = res.stdout || res.stderr;
  try {
    const doc = JSON.parse(raw);
    return {
      binExists: true,
      version: doc.version || 'unknown',
      providers: Number(doc.providers || 0),
      validationOk: Boolean(doc.validationOk),
      chatgptAccounts: Array.isArray(doc.chatgptAccounts)
        ? doc.chatgptAccounts.map((a) => ({
            email: a.email || a.name || a.id || 'unknown',
            planType: a.planType || 'unknown',
            status: a.status || 'unknown',
            active: Boolean(a.active),
          }))
        : [],
      syncedKeys: doc.antigravity && Array.isArray(doc.antigravity.syncedKeys) ? doc.antigravity.syncedKeys : [],
      inSync: Boolean(doc.antigravity && doc.antigravity.inSync),
      ideInSync: Boolean(doc.antigravity && doc.antigravity.ide && doc.antigravity.ide.inSync),
    };
  } catch {
    return {
      binExists: true,
      error: res.error || res.stderr || 'Failed to parse moonagy doctor --json output',
    };
  }
}

async function getWindowsEnv() {
  const script = `
    $out = @{}
    foreach ($k in @('CLOUD_CODE_URL','GOOGLE_GEMINI_BASE_URL','AICODE_ENDPOINT_URL','GEMINI_API_KEY')) {
      $out[$k] = [Environment]::GetEnvironmentVariable($k, 'User')
    }
    $out | ConvertTo-Json -Compress
  `;
  const res = await runExec('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], 8000);
  if (!res.ok) return { envEnabled: false, envVars: {}, error: res.error || res.stderr };
  try {
    const envVars = JSON.parse(res.stdout || '{}');
    const urlsOk = ENV_KEYS.every((k) => String(envVars[k] || '').trim().replace(/\/+$/, '') === GATEWAY);
    const keyOk = Boolean(String(envVars.GEMINI_API_KEY || '').trim());
    return { envEnabled: urlsOk && keyOk, envVars };
  } catch {
    return { envEnabled: false, envVars: {} };
  }
}

async function setWindowsEnv(enabled) {
  const script = enabled
    ? `
      foreach ($k in @('CLOUD_CODE_URL','GOOGLE_GEMINI_BASE_URL','AICODE_ENDPOINT_URL')) {
        [Environment]::SetEnvironmentVariable($k, '${GATEWAY}', 'User')
      }
      if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable('GEMINI_API_KEY', 'User'))) {
        [Environment]::SetEnvironmentVariable('GEMINI_API_KEY', 'moonagy-local', 'User')
      }
      Write-Output 'OK'
    `
    : `
      foreach ($k in @('CLOUD_CODE_URL','GOOGLE_GEMINI_BASE_URL','AICODE_ENDPOINT_URL')) {
        [Environment]::SetEnvironmentVariable($k, $null, 'User')
      }
      if ([Environment]::GetEnvironmentVariable('GEMINI_API_KEY', 'User') -eq 'moonagy-local') {
        [Environment]::SetEnvironmentVariable('GEMINI_API_KEY', $null, 'User')
      }
      Write-Output 'OK'
    `;
  const res = await runExec('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], 8000);
  if (!res.ok) throw new Error(res.stderr || res.error || 'Failed to update environment variables');
  return getWindowsEnv();
}

async function startGateway() {
  if (!fs.existsSync(BIN_PATH)) throw new Error(`Binary not found: ${BIN_PATH}`);
  const cur = await fetchOverview(1200);
  if (cur.online) return { ok: true, alreadyRunning: true };
  const child = spawn(BIN_PATH, ['serve'], {
    detached: true,
    stdio: 'ignore',
    windowsHide: true,
  });
  child.unref();
  for (let i = 0; i < 20; i += 1) {
    await sleep(250);
    const probe = await fetchOverview(1000);
    if (probe.online) return { ok: true, started: true };
  }
  throw new Error('Started moonagy serve, but gateway did not respond within 5s');
}

async function stopGateway() {
  await runExec('taskkill.exe', ['/IM', 'moonagy.exe', '/F'], 8000);
  await sleep(300);
  const probe = await fetchOverview(1000);
  return { ok: !probe.online };
}

async function relaunchAntigravity() {
  const script = `
    $candidates = @(
      (Join-Path $env:LOCALAPPDATA 'Programs\\Antigravity IDE\\Antigravity.exe'),
      (Join-Path $env:LOCALAPPDATA 'Programs\\antigravity\\Antigravity.exe'),
      (Join-Path $env:LOCALAPPDATA 'Programs\\Antigravity 2\\Antigravity.exe'),
      (Join-Path $env:LOCALAPPDATA 'Programs\\Antigravity\\Antigravity.exe'),
      (Join-Path $env:ProgramFiles 'Antigravity\\Antigravity.exe'),
      (Join-Path $env:ProgramFiles 'Antigravity 2\\Antigravity.exe')
    )
    $exe = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $exe) { exit 1 }
    $procs = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
    foreach ($p in $procs) { $null = $p.CloseMainWindow() }
    for ($i = 0; $i -lt 30; $i++) {
      Start-Sleep -Milliseconds 300
      $alive = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
      if (-not $alive) { break }
    }
    Start-Process -FilePath $exe
  `;
  const child = spawn('powershell.exe', ['-NoProfile', '-NonInteractive', '-WindowStyle', 'Hidden', '-Command', script], {
    detached: true,
    stdio: 'ignore',
    windowsHide: true,
  });
  child.unref();
}

async function ensureGatewayOnline() {
  const ov = await fetchOverview(1200);
  if (!ov.online) await startGateway();
}

async function restartGateway() {
  await stopGateway();
  await sleep(300);
  return startGateway();
}

async function toggleModel(providerId, modelId, enabled) {
  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 3000);
  if (!cfgRes.ok || !cfgRes.data) throw new Error('Gateway is offline or config is unavailable');
  const cfg = cfgRes.data.config || cfgRes.data;
  const providers = Array.isArray(cfg.providers) ? cfg.providers : [];
  const prov = providers.find((p) => (p.id || p.name) === providerId);
  if (!prov || !Array.isArray(prov.models)) throw new Error(`Provider not found: ${providerId}`);
  const mod = prov.models.find((m) => m.id === modelId);
  if (!mod) throw new Error(`Model not found: ${modelId}`);
  mod.enabled = Boolean(enabled);
  const putRes = await httpJson('/api/v1/config?sync=1', 'PUT', cfg, 8000);
  if (!putRes.ok) throw new Error((putRes.data && putRes.data.error) || `HTTP ${putRes.status}`);
  return { ok: true };
}

async function deleteModel(providerId, modelId) {
  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 3000);
  if (!cfgRes.ok || !cfgRes.data) throw new Error('Gateway is offline or config is unavailable');
  const cfg = cfgRes.data.config || cfgRes.data;
  const providers = Array.isArray(cfg.providers) ? cfg.providers : [];
  const prov = providers.find((p) => (p.id || p.name) === providerId);
  if (!prov || !Array.isArray(prov.models)) throw new Error(`Provider not found: ${providerId}`);
  prov.models = prov.models.filter((m) => m.id !== modelId);
  if (prov.models.length === 0) {
    cfg.providers = providers.filter((p) => (p.id || p.name) !== providerId);
  }
  const putRes = await httpJson('/api/v1/config?sync=1', 'PUT', cfg, 8000);
  if (!putRes.ok) throw new Error((putRes.data && putRes.data.error) || `HTTP ${putRes.status}`);
  return { ok: true };
}

async function getChatgptSnapshot() {
  const res = await runExec(BIN_PATH, ['chatgpt', 'status', '--json'], 8000);
  if (!res.ok) return '';
  try {
    const data = JSON.parse(res.stdout || '{}');
    const accs = Array.isArray(data.accounts) ? data.accounts : [];
    return accs.map((a) => `${a.id}:${a.status}:${a.updatedAt || ''}`).sort().join('|');
  } catch {
    return '';
  }
}

function watchChatgptLoginAndSync(prevSnap, provider) {
  let stopped = false;
  (async () => {
    for (let i = 0; i < 40 && !stopped; i += 1) {
      await sleep(3000);
      const curSnap = await getChatgptSnapshot();
      if (curSnap && curSnap !== prevSnap && curSnap.includes(':connected:')) {
        stopped = true;
        const r = await runExec(BIN_PATH, ['chatgpt', 'models', '--add', '--sync'], 20000);
        if (r.ok) {
          try {
            await restartGateway();
            await provider.pushState('ChatGPT models fetched, synced, and Gateway restarted!');
          } catch (err) {
            await provider.pushState(`ChatGPT models synced. Please click Restart (${err.message}).`, true);
          }
        }
        return;
      }
    }
  })().catch(() => {});
  return () => { stopped = true; };
}

async function startChatgptLogin(provider) {
  const prevSnap = await getChatgptSnapshot();
  const ov = await fetchOverview(1200);
  if (!ov.online) await startGateway();
  const signinStatus = async () => (await chatgptRequest('signin/status')).status;
  const pending = (st) => st?.status === 'starting' || st?.status === 'pending';
  let status = await signinStatus();
  if (!pending(status)) {
    const res = await httpJson('/api/v1/chatgpt/signin', 'POST', {}, 15000);
    status = res.data?.status;
    if (!res.ok && !(res.status === 409 && pending(status))) {
      throw new Error(res.data?.error || `Could not start ChatGPT sign-in (HTTP ${res.status})`);
    }
  }
  for (let i = 0; i < 20 && pending(status) && !status.loginUrl; i += 1) {
    await sleep(250);
    status = await signinStatus();
  }
  if (status?.status === 'success') return 'ChatGPT sign-in is already complete.';
  if (status?.status !== 'pending' || !status.loginUrl) {
    throw new Error(status?.error || 'ChatGPT sign-in is not ready. Try again in a moment.');
  }
  if (!await vscode.env.openExternal(vscode.Uri.parse(status.loginUrl))) {
    throw new Error('Could not open the ChatGPT sign-in page. Click + to retry.');
  }
  provider.stopChatgptWatch?.();
  provider.stopChatgptWatch = watchChatgptLoginAndSync(prevSnap, provider);
  return 'Browser opened for ChatGPT sign-in. Models will auto-sync once complete.';
}

function isProcessEnvReady() {
  const urlsOk = ENV_KEYS.every(
    (k) => String(process.env[k] || '').trim().replace(/\/+$/, '') === GATEWAY,
  );
  const keyOk = Boolean(String(process.env.GEMINI_API_KEY || '').trim());
  return urlsOk && keyOk;
}

async function chatgptRequest(action, body = null) {
  const result = await httpJson(`/api/v1/chatgpt/${action}`, body ? 'POST' : 'GET', body, 12000);
  if (!result.ok || result.data?.ok === false) {
    throw new Error(result.data?.error || `ChatGPT Gateway: HTTP ${result.status}`);
  }
  return result.data;
}

function accountsByPriority(accounts) {
  return (Array.isArray(accounts) ? accounts : [])
    .map((account, index) => ({ account, priority: account.priority > 0 ? account.priority : 1000 + index }))
    .sort((a, b) => a.priority - b.priority || Number(Boolean(b.account.active)) - Number(Boolean(a.account.active)))
    .map(({ account }) => account);
}

async function testModel(providerId, modelId) {
  const res = await httpJson('/api/v1/providers/test', 'POST', { providerId, modelId }, 22000);
  if (!res.ok || res.data?.ok === false) {
    throw new Error(res.data?.error || `HTTP ${res.status}`);
  }
  const ms = Number(res.data?.latencyMs || 0);
  return ms > 0 ? `OK (${modelId} · ${ms}ms)` : `OK (${modelId})`;
}

async function getState(context, chromeStatus = null) {
  const autoEnabled = context ? context.globalState.get('moonagy.autoEnabled', true) : true;
  const searchAiSettings = context
    ? context.globalState.get('moonagy.searchAiSettings', DEFAULT_SEARCH_AI_SETTINGS)
    : DEFAULT_SEARCH_AI_SETTINGS;
  const [overview, doctor, env, providers, chatgpt, chatgptUsage] = await Promise.all([
    fetchOverview(2500),
    getDoctorSummary(),
    getWindowsEnv(),
    fetchMaskedProviders(),
    chatgptRequest('accounts').catch(() => null),
    chatgptRequest('usage').catch(() => null),
  ]);
  const usageById = {};
  if (chatgptUsage && Array.isArray(chatgptUsage.accounts)) {
    chatgptUsage.accounts.forEach((u) => {
      if (u && u.accountId) usageById[u.accountId] = u;
    });
  }
  return {
    chatgpt: chatgpt ? { ...chatgpt, accounts: accountsByPriority(chatgpt.accounts), usageById } : null,
    gatewayUrl: GATEWAY,
    autoEnabled,
    processEnvReady: isProcessEnvReady(),
    overview,
    doctor,
    env,
    providers,
    searchAi: {
      settings: searchAiSettings,
      summary: getSearchAiSummary(providers),
      chrome: chromeStatus,
    },
  };
}

let ensurePromise = null;
async function ensureReady(context, force = false) {
  if (ensurePromise) return ensurePromise;
  ensurePromise = (async () => {
    const autoEnabled = context ? context.globalState.get('moonagy.autoEnabled', true) : true;
    if (!force && !autoEnabled) return;

    const env = await getWindowsEnv();
    if (!env.envEnabled) {
      await setWindowsEnv(true).catch(() => {});
    }

    if (!fs.existsSync(BIN_PATH)) return;

    let ov = await fetchOverview(1500);
    if (!ov.online) {
      await startGateway().catch(() => {});
      ov = await fetchOverview(1500);
    }

    const [doc, providers] = await Promise.all([
      getDoctorSummary(),
      fetchMaskedProviders(),
    ]);
    if (!doc.binExists) return;

    const hasChatgptModels = providers.some(
      (p) => (p.type === 'chatgpt' || String(p.id || p.name).toLowerCase().includes('chatgpt')) &&
        Array.isArray(p.models) && p.models.length > 0,
    );

    if (doc.chatgptAccounts.length > 0 && !hasChatgptModels) {
      const r = await runExec(BIN_PATH, ['chatgpt', 'models', '--add', '--sync'], 20000);
      if (r.ok) {
        await restartGateway().catch(() => {});
        return;
      }
    }

    if (!doc.inSync || !doc.ideInSync) {
      await runExec(BIN_PATH, ['sync-antigravity'], 12000);
    }

    const syncedCount = Array.isArray(doc.syncedKeys) ? doc.syncedKeys.length : 0;
    const ovAfter = await fetchOverview(1500);
    if (ovAfter.online && syncedCount > 0 && ovAfter.liveModels.length === 0) {
      await restartGateway().catch(() => {});
    }
  })().finally(() => {
    ensurePromise = null;
  });
  return ensurePromise;
}

class MoonAgyViewProvider {
  constructor(statusBarItem, context) {
    this.view = null;
    this.statusBarItem = statusBarItem;
    this.context = context;
    this.isBusy = false;
    this.refreshTimer = null;
    this.lastChromeStatus = null;
  }

  updateStatusBar(state) {
    if (!this.statusBarItem) return;
    const online = Boolean(state && state.overview && state.overview.online);
    const liveCount = state && state.overview && Array.isArray(state.overview.liveModels) ? state.overview.liveModels.length : 0;
    this.statusBarItem.text = online ? `$(server) MoonAGY: ON (${liveCount})` : '$(circle-slash) MoonAGY: OFF';
    this.statusBarItem.tooltip = 'Click to open MoonAGY';
  }

  async pushState(toast = null, isErr = false, isAuto = false) {
    const state = await getState(this.context, this.lastChromeStatus);
    this.updateStatusBar(state);
    if (this.view) {
      this.view.webview.postMessage({ type: 'state', state, toast, isErr, isAuto });
    }
    return state;
  }

  async ensureAndPush(isAuto = false) {
    await ensureReady(this.context).catch(() => {});
    return this.pushState(null, false, isAuto);
  }

  resolveWebviewView(webviewView) {
    this.view = webviewView;
    webviewView.webview.options = { enableScripts: true };
    webviewView.webview.html = getHtml();

    if (this.refreshTimer) clearInterval(this.refreshTimer);
    this.refreshTimer = setInterval(() => {
      if (webviewView.visible && !this.isBusy) {
        this.ensureAndPush(true).catch(() => {});
      }
    }, 5000);

    webviewView.onDidChangeVisibility(() => {
      if (webviewView.visible && !this.isBusy) {
        this.ensureAndPush(true).catch(() => {});
      }
    });

    webviewView.onDidDispose(() => {
      if (this.refreshTimer) {
        clearInterval(this.refreshTimer);
        this.refreshTimer = null;
      }
      this.view = null;
    });

    webviewView.webview.onDidReceiveMessage(async (msg) => {
      if (!msg || !msg.type) return;
      this.isBusy = true;
      try {
        switch (msg.type) {
          case 'customProvider': {
            const custom = require('./custom_provider');
            const reply = data => webviewView.webview.postMessage({type: 'customResult', ...data});
            if (msg.action === 'parse') {
              await reply({fields: custom.parseCurl(msg.curl), toast: 'Review the destination and API key before connecting.'});
              break;
            }
            const {args, payload} = custom.draft(msg);
            if (msg.action === 'save') {
              const result = await runExec(BIN_PATH, args, 20000, { MOONAGY_TMP_KEY: payload.apiKey });
              if (!result.ok) throw Error('Could not add provider. Check gateway installation, URL, model IDs and alias.');
              await restartGateway();
              await reply({saved: true});
              await this.pushState('Provider saved and synced.');
            } else {
              await ensureGatewayOnline();
              const ids = await custom.probe(msg.action, payload, httpJson);
              await reply({ids, toast: ids.length ? 'Select models below.' : 'Passed: ' + msg.action + ' / ' + payload.modelId});
            }
            break;
          }
          case 'loadState':
            await this.ensureAndPush(false);
            break;
          case 'toggleMaster': {
            const enabled = Boolean(msg.enabled);
            if (this.context) {
              await this.context.globalState.update('moonagy.autoEnabled', enabled);
            }
            if (enabled) {
              await ensureReady(this.context, true);
              await this.pushState('MoonAGY enabled! Gateway & routing are active.');
            } else {
              await stopGateway();
              await setWindowsEnv(false);
              await this.pushState('MoonAGY disabled. Default routing restored.');
            }
            break;
          }
          case 'relaunchAntigravity':
            await relaunchAntigravity();
            await this.pushState('Restarting Antigravity...');
            break;
          case 'gatewayRestart':
            await ensureReady(this.context, true);
            await restartGateway();
            await this.pushState('MoonAGY Gateway restarted!');
            break;
          case 'toggleModel':
            await toggleModel(msg.providerId, msg.modelId, msg.enabled);
            await this.pushState(`${msg.enabled ? 'Enabled' : 'Disabled'} model ${msg.modelId}.`);
            break;
          case 'testModel': {
            const msgText = await testModel(msg.providerId, msg.modelId);
            await this.pushState(msgText);
            break;
          }
          case 'deleteModel':
            await deleteModel(msg.providerId, msg.modelId);
            await this.pushState(`Deleted model ${msg.modelId}.`);
            break;
          case 'chatgptToggle':
          case 'chatgptActivate':
          case 'chatgptRemove': {
            const accountId = typeof msg.accountId === 'string' ? msg.accountId.trim() : '';
            if (!accountId) throw new Error('Missing ChatGPT account ID');
            const action = { chatgptToggle: 'toggle', chatgptActivate: 'activate', chatgptRemove: 'remove' }[msg.type];
            if (action === 'remove') {
              const confirm = await vscode.window.showWarningMessage('Remove this ChatGPT account from MoonAGY?', { modal: true }, 'Remove');
              if (confirm !== 'Remove') { await this.pushState(); break; }
            }
            await chatgptRequest(action, action === 'toggle' ? { accountId, enabled: msg.enabled === true } : { accountId });
            await this.pushState('ChatGPT account updated.');
            break;
          }
          case 'chatgptMove': {
            if (msg.direction !== 'up' && msg.direction !== 'down') throw new Error('Invalid move direction');
            const current = await chatgptRequest('accounts');
            const order = accountsByPriority(current.accounts).map((a) => a.id);
            const from = order.indexOf(msg.accountId);
            const to = from + (msg.direction === 'up' ? -1 : 1);
            if (from < 0) throw new Error('ChatGPT account not found');
            if (to >= 0 && to < order.length) {
              [order[from], order[to]] = [order[to], order[from]];
              await chatgptRequest('reorder', { order });
            }
            await this.pushState('Account priority saved.');
            break;
          }
          case 'chatgptPool': {
            if (!['fill-first', 'round-robin'].includes(msg.strategy)) throw new Error('Invalid pool strategy');
            const current = await chatgptRequest('accounts');
            await chatgptRequest('pool', { strategy: msg.strategy, stickyLimit: current.pool?.stickyLimit || 3 });
            await this.pushState('ChatGPT pool strategy updated.');
            break;
          }
          case 'chatgptLogin': {
            const text = await startChatgptLogin(this);
            await this.pushState(text);
            break;
          }
          case 'claudeSaveKey': {
            const res = await saveClaudeApiKey(msg.apiKey, { httpJson, ensureGatewayOnline });
            const verb = res.updated ? 'Updated' : 'Saved';
            await this.pushState(`${verb} Claude API Key & synced ${res.totalModels} model(s).`);
            break;
          }
          case 'claudeRefreshModels': {
            const res = await refreshClaudeModels({ httpJson, ensureGatewayOnline });
            await this.pushState(`Refreshed Claude models (+${res.addedModels} new, ${res.totalModels} total).`);
            break;
          }
          case 'detectLocal': {
            const r = await runExec(BIN_PATH, ['detect-local', '--add', '--sync', '--json'], 20000);
            if (!r.ok) throw new Error(r.stderr || r.error || 'Failed to detect local LLMs');
            await restartGateway();
            await this.pushState('Detected Local LLMs & restarted Gateway!');
            break;
          }
          case 'refreshAllModels': {
            await ensureGatewayOnline();
            const res = await httpJson('/api/v1/providers/refresh', 'POST', { force: true }, 25000);
            if (!res.ok) throw new Error(res.data?.error || `HTTP ${res.status}`);
            const added = Number(res.data?.addedCount || 0);
            await this.pushState(added > 0 ? `Added ${added} new model(s) & synced!` : 'All models are up to date.');
            break;
          }
          case 'searchAiToggleModel': {
            const saved = this.context
              ? this.context.globalState.get('moonagy.searchAiSettings', DEFAULT_SEARCH_AI_SETTINGS)
              : DEFAULT_SEARCH_AI_SETTINGS;
            if (msg.action === 'remove') {
              await removeSearchAiProvider({ httpJson, ensureGatewayOnline });
              await this.pushState('Removed Google Search AI Mode from picker.');
            } else {
              await upsertSearchAiProvider({ settings: saved, httpJson, ensureGatewayOnline });
              await this.pushState('Added Google Search AI Mode to Model Picker!');
            }
            break;
          }
          case 'searchAiSaveSettings': {
            const norm = normalizeSearchAiSettings({
              cdpUrl: msg.cdpUrl,
              backgroundTab: msg.backgroundTab,
              emulateTools: msg.emulateTools,
            });
            if (this.context) {
              await this.context.globalState.update('moonagy.searchAiSettings', norm);
            }
            const providers = await fetchMaskedProviders();
            if (getSearchAiSummary(providers).added) {
              await upsertSearchAiProvider({ settings: norm, httpJson, ensureGatewayOnline });
              await this.pushState('Browser Bridge settings saved & model synced!');
            } else {
              await this.pushState('Browser Bridge settings saved.');
            }
            break;
          }
          case 'searchAiCheckChrome': {
            const norm = normalizeSearchAiSettings({
              cdpUrl: msg.cdpUrl || (this.context && this.context.globalState.get('moonagy.searchAiSettings', DEFAULT_SEARCH_AI_SETTINGS).cdpUrl),
            });
            const status = await checkChromeRemoteDebugging(norm.cdpUrl);
            this.lastChromeStatus = { ...status, cdpUrl: norm.cdpUrl };
            if (status.ok) {
              await this.pushState(`Chrome detected: ${status.browser}`);
            } else {
              await this.pushState(`Chrome check failed: ${status.error}`, true);
            }
            break;
          }
          case 'searchAiLaunchChrome': {
            const norm = normalizeSearchAiSettings({
              cdpUrl: msg.cdpUrl || (this.context && this.context.globalState.get('moonagy.searchAiSettings', DEFAULT_SEARCH_AI_SETTINGS).cdpUrl),
            });
            await ensureGatewayOnline();
            const res = await httpJson('/api/v1/search-ai/launch-chrome', 'POST', {
              cdpUrl: norm.cdpUrl,
              headless: Boolean(msg.headless),
            }, 12000);
            if (!res.ok || res.data?.ok === false) {
              throw new Error(res.data?.error || `Launch Chrome failed (HTTP ${res.status})`);
            }
            const status = await checkChromeRemoteDebugging(norm.cdpUrl);
            this.lastChromeStatus = { ...status, cdpUrl: norm.cdpUrl };
            const modeText = msg.headless ? 'Headless Chrome' : 'Dedicated Chrome';
            await this.pushState(res.data?.alreadyRunning ? `${modeText} already running on port ${res.data.port}.` : `${modeText} started on port ${res.data.port}!`);
            break;
          }
          case 'connectGemini':
          case 'addProvider': {
            const guided = msg.type === 'connectGemini' || msg.action === 'connectGemini';
            const preset = guided ? 'gemini' : String(msg.preset || '').trim();
            let model = String(msg.model || '').trim();
            let apiKey = String(msg.apiKey || '').trim();
            if (guided) {
              apiKey = (await vscode.window.showInputBox({ title: 'Connect Gemini Chat', password: true, ignoreFocusOut: true, prompt: 'Google AI Studio API key (saved locally by MoonAGY). Gemini API quotas and billing apply.' }))?.trim();
              if (!apiKey) { await this.pushState('Gemini setup cancelled.'); break; }
              const models = await listGeminiChatModels(apiKey);
              model = await vscode.window.showQuickPick(models, { title: 'Gemini Chat — Add & Sync', placeHolder: 'Select a model to save the key and restart Gateway. Check pricing in AI Studio.' });
              if (!model) { await this.pushState('Gemini setup cancelled.'); break; }
            }
            if (!preset || !apiKey) throw new Error('Please fill in Preset and API Key');
            let balanceText = '';
            if (preset === 'deepseek' || preset === 'deepseek-v4') {
              const bal = await verifyDeepSeekKey(apiKey);
              if (bal) balanceText = ` (Balance: ${bal})`;
            }
            const r = await runExec(
              BIN_PATH,
              ['add-provider', '--preset', preset, ...(guided ? ['--id', 'gemini-chat', '--name', 'Gemini Chat', '--alias', 'chat-' + model] : []), '--api-key-env', 'MOONAGY_TMP_KEY', ...(model ? ['--model', model] : []), '--sync', '--json'],
              20000,
              { MOONAGY_TMP_KEY: apiKey },
            );
            if (!r.ok) throw new Error(r.stderr || r.error || 'Failed to add provider');
            await restartGateway();
            await this.pushState(`Added ${preset}/${model || 'default'}${balanceText} and restarted Gateway!`);
            break;
          }
          default:
            break;
        }
      } catch (err) {
        await this.pushState(`Error: ${err && err.message ? err.message : String(err)}`, true);
      } finally {
        this.isBusy = false;
      }
    });

    this.ensureAndPush(false).catch(() => {});
  }
}

function getHtml() {
  const nonce = crypto.randomBytes(16).toString('hex');
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-${nonce}';" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<style>
  :root {
    --radius-card: 8px;
    --radius-control: 5px;
    --surface-subtle: rgba(128, 128, 128, 0.08);
    --border-subtle: var(--vscode-panel-border, rgba(128, 128, 128, 0.25));
    --muted: var(--vscode-descriptionForeground);
  }
  * { box-sizing: border-box; }
  body {
    margin: 0; padding: 6px 10px 14px;
    color: var(--vscode-foreground);
    background: var(--vscode-sideBar-background);
    font-family: var(--vscode-font-family);
    font-size: 12px; line-height: 1.45;
  }
  .wrap { display: grid; gap: 8px; }
  .topbar {
    position: sticky; top: 0; z-index: 10;
    display: flex; justify-content: space-between; align-items: center; gap: 6px; flex-wrap: wrap;
    background: var(--vscode-sideBar-background);
    padding: 4px 0;
  }
  .tabs { display: flex; gap: 2px; }
  .tab {
    background: transparent; color: var(--muted);
    border: 1px solid transparent; border-radius: var(--radius-control);
    padding: 4px 8px; cursor: pointer; font-size: 11px; font-weight: 500;
  }
  .tab:hover { color: var(--vscode-foreground); background: var(--surface-subtle); }
  .tab.active {
    color: var(--vscode-foreground);
    background: var(--vscode-list-activeSelectionBackground, rgba(128, 128, 128, 0.22));
    border-color: var(--border-subtle);
    font-weight: 600;
  }
  .badge {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px; border-radius: 999px; font-size: 10px; font-weight: 700;
    letter-spacing: 0.02em;
    border: 1px solid var(--border-subtle);
  }
  .badge::before { content: ""; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
  .ok { color: #5ec269; border-color: rgba(94, 194, 105, 0.45); background: rgba(94, 194, 105, 0.08); }
  .err { color: var(--vscode-errorForeground, #f48771); border-color: rgba(244, 135, 113, 0.45); background: rgba(244, 135, 113, 0.08); }
  .warn { color: #e2b93b; border-color: rgba(226, 185, 59, 0.45); background: rgba(226, 185, 59, 0.08); }
  .info { color: var(--vscode-textLink-foreground, #4ea1ff); border-color: rgba(78, 161, 255, 0.4); background: rgba(78, 161, 255, 0.08); }
  .card {
    border: 1px solid var(--border-subtle);
    background: var(--vscode-editor-background);
    border-radius: var(--radius-card);
    padding: 10px; display: grid; gap: 8px;
  }
  details.card { padding: 0; gap: 0; }
  details.card > summary {
    list-style: none; cursor: pointer; padding: 10px;
    display: flex; justify-content: space-between; align-items: center; gap: 6px;
    font-weight: 600;
  }
  details.card > summary::-webkit-details-marker { display: none; }
  details.card > summary .chev { transition: transform 0.15s ease; color: var(--muted); }
  details.card[open] > summary .chev { transform: rotate(180deg); }
  .card-body { padding: 0 10px 10px; display: grid; gap: 8px; border-top: 1px solid var(--border-subtle); padding-top: 8px; }
  .title { font-weight: 600; display: flex; justify-content: space-between; align-items: center; gap: 6px; }
  .muted { color: var(--muted); font-size: 11px; }
  .mono { font-family: var(--vscode-editor-font-family, monospace); font-size: 11px; }
  .stats-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; }
  .stat-tile {
    background: var(--surface-subtle);
    border: 1px solid var(--border-subtle);
    border-radius: 6px; padding: 6px 8px;
    display: grid; gap: 1px;
  }
  .stat-val { font-size: 13px; font-weight: 700; line-height: 1.2; }
  .stat-lbl { font-size: 10px; color: var(--muted); }
  .btns { display: flex; flex-wrap: wrap; gap: 6px; }
  .btns.two-col { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
  button.btn {
    border: 1px solid var(--vscode-button-border, var(--border-subtle));
    background: var(--vscode-button-secondaryBackground);
    color: var(--vscode-button-secondaryForeground);
    border-radius: var(--radius-control); padding: 6px 10px; cursor: pointer; font-size: 11px; font-weight: 500;
  }
  button.btn:hover:not(:disabled) { filter: brightness(1.08); }
  button.btn.primary {
    background: var(--vscode-button-background);
    color: var(--vscode-button-foreground);
    border-color: transparent;
  }
  button.btn.danger { color: var(--vscode-errorForeground, #f48771); }
  button:disabled { opacity: 0.5; cursor: not-allowed; }
  .banner {
    border-radius: 6px; padding: 8px 10px; font-size: 11px;
    border: 1px solid var(--border-subtle);
    background: var(--vscode-inputValidation-warningBackground, rgba(226, 185, 59, 0.12));
  }
  .banner.err {
    background: var(--vscode-inputValidation-errorBackground, rgba(244, 135, 113, 0.14));
  }
  .field { display: grid; gap: 4px; }
  .row-between { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
  .input-wrap { position: relative; display: flex; align-items: center; width: 100%; }
  .input-wrap input { padding-right: 30px; }
  .input-eye { position: absolute; right: 3px; width: 24px; height: 24px; }
  .input-eye:hover:not(:disabled) { color: var(--vscode-foreground); background: var(--vscode-toolbar-hoverBackground); border-color: transparent; }
  #curlText { width:100%; resize:vertical; color:var(--vscode-input-foreground); background:var(--vscode-input-background); }
  #curlPanel summary { cursor:pointer; margin-bottom:6px; }
  #customChecks { width:100%; }
  #customModels { max-height:160px; overflow:auto; overflow-wrap:anywhere; }
  #customModels label, #customFields label { display:block; margin:6px 0; }
  .select-wrap { position: relative; display: flex; align-items: center; width: 100%; }
  .select-chev { position: absolute; right: 10px; color: var(--muted); pointer-events: none; }
  input[type="text"], input[type="password"], input[type="search"], select {
    width: 100%; padding: 6px 9px; border-radius: var(--radius-control); font-size: 11px;
    color: var(--vscode-input-foreground);
    background: var(--vscode-input-background);
    border: 1px solid var(--vscode-input-border, var(--border-subtle));
  }
  select {
    appearance: none; -webkit-appearance: none;
    padding: 6px 34px 6px 10px;
    cursor: pointer;
  }
  select:disabled { opacity: 0.55; cursor: not-allowed; }
  .steps-box {
    background: var(--surface-subtle);
    border: 1px dashed var(--border-subtle);
    border-radius: 6px; padding: 8px 10px;
    display: grid; gap: 3px; font-size: 11px; color: var(--muted);
  }
  .list { display: grid; gap: 6px; }
  .item {
    display: flex; justify-content: space-between; align-items: center; gap: 8px;
    padding: 7px 9px; border-radius: 6px; border: 1px solid var(--border-subtle);
    background: var(--surface-subtle);
  }
  .item-actions { display: flex; align-items: center; gap: 6px; flex-shrink: 0; }
  .account-name { overflow-wrap: anywhere; }
  .account-row { flex-wrap: wrap; gap: 4px 6px; }
  .account-row .account-name { flex: 1 1 100px; min-width: 0; }
  .account-row .item-actions { gap: 3px; margin-left: auto; }
  .account-row .icon-btn { width: 22px; height: 24px; }
  .account-move svg { pointer-events: none; }
  .account-move:hover:not(:disabled) { color: var(--vscode-foreground); background: var(--vscode-toolbar-hoverBackground); border-color: transparent; }
  .account-active { color: var(--vscode-charts-yellow, #e5b648); }
  .account-active[aria-pressed="true"]:disabled { opacity: 1; }
  .account-activate:hover:not(:disabled) { color: var(--vscode-charts-yellow, #e5b648); background: var(--vscode-toolbar-hoverBackground); border-color: transparent; }
  .icon-btn:focus-visible, .switch input:focus-visible + .slider { outline: 1px solid var(--vscode-focusBorder); outline-offset: 2px; }
  .switch { position: relative; display: inline-block; width: 32px; height: 18px; cursor: pointer; flex-shrink: 0; }
  .switch input { opacity: 0; width: 0; height: 0; position: absolute; }
  .slider {
    position: absolute; inset: 0; border-radius: 999px; transition: 0.18s ease;
    background: rgba(128, 128, 128, 0.35); border: 1px solid var(--border-subtle);
  }
  .slider::before {
    content: ""; position: absolute; width: 12px; height: 12px; left: 2px; top: 2px;
    border-radius: 50%; background: #ffffff; transition: 0.18s ease;
  }
  .switch input:checked + .slider {
    background: var(--vscode-button-background, #007acc); border-color: transparent;
  }
  .switch input:checked + .slider::before { transform: translateX(14px); }
  .switch input:disabled + .slider { opacity: 0.5; cursor: not-allowed; }
  .icon-btn {
    display: inline-flex; align-items: center; justify-content: center;
    width: 24px; height: 24px; padding: 0; border-radius: 5px;
    border: 1px solid transparent; background: transparent; cursor: pointer;
    color: var(--muted);
  }
  .icon-btn:hover:not(:disabled) {
    color: var(--vscode-errorForeground, #f48771);
    background: rgba(244, 135, 113, 0.14);
    border-color: rgba(244, 135, 113, 0.35);
  }
  .icon-btn:disabled { opacity: 0.45; cursor: not-allowed; }
  .chip {
    display: inline-block; padding: 2px 6px; border-radius: 4px; font-size: 10px;
    border: 1px solid var(--border-subtle); margin: 2px 3px 2px 0;
  }
  .hidden { display: none; }
  .toast { font-size: 11px; min-height: 0; }
  #alerts:empty, .toast:empty { display: none; }
</style>
</head>
<body>
<div class="wrap">
  <div class="topbar">
    <div class="tabs">
      <button type="button" class="tab active" data-tab="overview">Overview</button>
      <button type="button" class="tab" data-tab="models">Models</button>
      <button type="button" class="tab" data-tab="settings">Settings</button>
    </div>
    <div style="display:flex;align-items:center;gap:6px">
      <button type="button" id="btnRestart" class="icon-btn account-move" title="Restart Gateway" aria-label="Restart Gateway">
        <svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/></svg>
      </button>
      <span id="gwBadge" class="badge">...</span>
      <label class="switch" title="Turn MoonAGY ON/OFF (auto-manages Gateway, Windows Env &amp; Sync)">
        <input id="masterSwitch" type="checkbox" checked />
        <span class="slider"></span>
      </label>
    </div>
  </div>

  <div id="alerts"></div>
  <div id="toast" class="toast muted"></div>

  <div id="tab-overview" class="wrap">
    <div class="card">
      <div class="title">
        <span>ChatGPT Subscription</span>
        <div class="item-actions">
          <button type="button" id="poolSettings" class="icon-btn account-move hidden" aria-label="Account selection">
            <svg id="fillFirstIcon" aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M3 4h10M3 8h7M3 12h4"/></svg>
            <svg id="roundRobinIcon" class="hidden" aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2 5h11m-3-3 3 3-3 3M14 11H3m3-3-3 3 3 3"/></svg>
          </button>
          <button type="button" id="btnChatgptLogin" class="icon-btn account-activate" title="Sign in with ChatGPT" aria-label="Sign in with ChatGPT">
            <svg aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3v10M3 8h10"/></svg>
          </button>
        </div>
      </div>
      <div id="accountsList" class="list muted">Loading accounts...</div>
    </div>

    <div class="card">
      <div class="title">
        <span>Google Search AI Mode</span>
        <span id="searchAiBadge" class="badge warn">NOT ADDED</span>
      </div>
      <div id="searchAiSummaryText" class="muted">Add Google Search AI Mode to Antigravity's model picker and configure the Chrome Browser Bridge in Settings.</div>
      <div class="btns">
        <button type="button" id="btnSearchAiAdd" class="btn primary">Add Model to Picker</button>
        <button type="button" id="btnSearchAiRemove" class="btn danger hidden">Remove</button>
        <button type="button" id="btnSearchAiOpenSettings" class="btn">Browser Settings</button>
      </div>
    </div>

    <details id="claudeCard" class="card">
      <summary>
        <span>Claude (Anthropic API)</span>
        <div style="display:flex;align-items:center;gap:6px">
          <span id="claudeBadge" class="badge">...</span>
          <svg class="chev" aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M4 6l4 4 4-4"/></svg>
        </div>
      </summary>
      <div class="card-body">
        <div id="claudeStatus" class="muted">Checking...</div>
        <div class="field">
          <label class="muted" for="claudeApiKeyInput">API Key (Anthropic Console &middot; pay-per-use)</label>
          <div class="input-wrap">
            <input id="claudeApiKeyInput" type="password" placeholder="sk-ant-..." autocomplete="off" />
            <button type="button" id="btnToggleClaudeKey" class="icon-btn input-eye" title="Show API Key" aria-label="Show API Key">
              <svg id="claudeEyeOpenIcon" aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>
              <svg id="claudeEyeOffIcon" class="hidden" aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"/><line x1="1" y1="1" x2="23" y2="23"/></svg>
            </button>
          </div>
        </div>
        <div class="btns">
          <button type="button" id="btnSaveClaudeKey" class="btn primary">Add &amp; Sync</button>
          <button type="button" id="btnRefreshClaudeModels" class="btn hidden">Refresh Models</button>
        </div>
      </div>
    </details>

    <div class="card">
      <div class="title"><span>Quick Connect</span></div>
      <div class="btns two-col">
        <button type="button" id="connectGemini" class="btn primary">Gemini Chat</button>
        <button type="button" id="btnDetectLocal" class="btn">Detect Local LLM</button>
      </div>
    </div>
  </div>

  <div id="tab-models" class="wrap hidden">
    <div class="card">
      <div class="title">
        <span>Models</span>
        <div class="item-actions">
          <span id="modelsCount" class="muted"></span>
          <button type="button" id="btnModelsRefresh" class="btn" style="padding:3px 8px">Refresh</button>
        </div>
      </div>
      <input id="modelsFilter" type="search" placeholder="Filter models or providers..." />
      <div id="modelsList" class="list"></div>
    </div>
  </div>

  <div id="tab-settings" class="wrap hidden">
    <div class="card">
      <div class="title">
        <span>Google Search AI Mode &middot; Browser Bridge</span>
        <span id="chromeStatusBadge" class="badge warn">UNCHECKED</span>
      </div>
      <div id="chromeStatusDetail" class="muted">Configure Chrome Remote Debugging for background AI Mode chat.</div>
      <div class="field">
        <label class="muted" for="searchAiCdpUrl">Chrome Remote Debugging URL</label>
        <input id="searchAiCdpUrl" type="text" placeholder="http://127.0.0.1:9222" />
      </div>
      <div class="row-between">
        <span class="muted">Open in background tab</span>
        <label class="switch">
          <input id="searchAiBgTab" type="checkbox" checked />
          <span class="slider"></span>
        </label>
      </div>
      <div class="row-between">
        <span class="muted">Emulate read-only tools (<span class="mono">read_file</span>, <span class="mono">list_directory</span>)</span>
        <label class="switch">
          <input id="searchAiEmulateTools" type="checkbox" checked />
          <span class="slider"></span>
        </label>
      </div>
      <div class="btns">
        <button type="button" id="btnSearchAiSave" class="btn primary">Save Settings</button>
        <button type="button" id="btnSearchAiCheck" class="btn">Check Chrome</button>
        <button type="button" id="btnSearchAiSync" class="btn">Add / Sync Model</button>
      </div>
      <div class="btns two-col">
        <button type="button" id="btnSearchAiLaunchVisible" class="btn">Launch Chrome (Login)</button>
        <button type="button" id="btnSearchAiLaunchHeadless" class="btn">Run Headless</button>
      </div>
      <div class="steps-box">
        <div><strong>Dedicated Profile (no Allow prompt):</strong> Click <strong>Launch Chrome (Login)</strong>, sign in to Google once, then use <strong>Run Headless</strong> anytime (use port <span class="mono">9333</span> if main Chrome uses <span class="mono">9222</span>).</div>
        <div><strong>Existing Chrome (Allow once/session):</strong> Enable <span class="mono">chrome://inspect/#remote-debugging</span> and click <strong>Check Chrome</strong>.</div>
      </div>
    </div>

    <div class="card">
      <div class="title"><span>Add Custom API Provider</span></div>
      <div class="field">
        <label class="muted" for="presetInput">Preset</label>
        <div class="select-wrap">
          <select id="presetInput">
            <option value="openrouter">openrouter</option>
            <option value="custom">Custom API</option>
            <option value="flyrouter">FlyRouter</option>
            <option value="openai">openai</option>
            <option value="openai-responses">openai-responses</option>
            <option value="anthropic">anthropic</option>
            <option value="deepseek">deepseek</option>
            <option value="deepseek-v4">deepseek-v4</option>
            <option value="gemini">gemini</option>
            <option value="qwen">qwen</option>
            <option value="groq">groq</option>
            <option value="together">together</option>
            <option value="fireworks">fireworks</option>
            <option value="zai">zai</option>
            <option value="kimi">kimi</option>
          </select>
          <svg class="select-chev" aria-hidden="true" width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M4 6l4 4 4-4"/></svg>
        </div>
      </div>
      <div class="field">
        <details id="curlPanel">
          <summary>Import cURL</summary>
          <textarea id="curlText" rows="4" spellcheck="false" autocomplete="off" placeholder="Paste a POST example here (visible text)"></textarea>
          <button class="btn" id="parseCurl">Parse &amp; Fill</button>
        </details>
        <div id="customFields" class="hidden">
          <label for="customName">Provider Name</label>
          <input type="text" id="customName" placeholder="Unique provider name" />
          <label for="customApi">API Format</label>
          <div class="select-wrap"><select id="customApi">
            <option value="openai-compatible">OpenAI Chat Completions</option>
            <option value="openai-responses">OpenAI Responses</option>
            <option value="anthropic-messages">Anthropic Messages</option>
          </select><svg class="select-chev" aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor"><path d="M4 6l4 4 4-4"/></svg></div>
          <label for="customUrl">Base URL</label>
          <input type="text" id="customUrl" placeholder="https://api.example.com/v1" />
        </div>
        <label class="muted" for="modelInput">Model ID</label>
        <input id="modelInput" type="text" placeholder="Optional: leave blank for preset default" />
      </div>
      <div class="field">
        <label class="muted" for="apiKeyInput">API Key</label>
        <div class="input-wrap">
          <input id="apiKeyInput" type="password" placeholder="sk-..." />
          <button type="button" id="btnToggleApiKey" class="icon-btn input-eye" title="Show API Key" aria-label="Show API Key">
            <svg id="eyeOpenIcon" aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>
            <svg id="eyeOffIcon" class="hidden" aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"/><line x1="1" y1="1" x2="23" y2="23"/></svg>
          </button>
        </div>
      </div>
      <div class="btns">
        <div class="hidden" id="customChecks">
          <div class="btns"><button class="btn" id="fetchCustom">Fetch Models</button><button class="btn" id="testCustom">Test Connection</button><button class="btn" id="toolsCustom">Test Tools</button></div>
          <div class="muted">Tests use the first model and may incur charges.</div>
          <div id="customModels"></div>
          <input type="text" id="customAlias" aria-label="Model alias" placeholder="Optional alias (single model)" />
        </div>
      </div>
      <div class="btns">
        <button type="button" id="btnAddProvider" class="btn primary">Add &amp; Sync</button>
      </div>
    </div>

    <div class="card">
      <div class="title">
        <span>System &amp; Windows Routing</span>
        <span id="envBadge" class="badge">...</span>
      </div>
      <div class="muted">Manages Windows user environment variables and Antigravity IDE/CLI sync.</div>
      <div class="btns">
        <button type="button" id="btnSettingsRestart" class="btn">Restart Gateway</button>
      </div>
    </div>
  </div>
</div>

<script nonce="${nonce}">
const vscode = acquireVsCodeApi();
let busy = false;
let accountMarkup;
let lastState = null;

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function switchTab(tab) {
  document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.dataset.tab === tab));
  ['overview', 'models', 'settings'].forEach((k) => {
    document.getElementById('tab-' + k).classList.toggle('hidden', k !== tab);
  });
}

function setBusy(v, msg, isErr) {
  busy = v;
  document.querySelectorAll('button.btn, #btnRestart, #btnChatgptLogin, #poolSettings, #presetInput').forEach((b) => { b.disabled = v; });
  ['masterSwitch', 'searchAiBgTab', 'searchAiEmulateTools'].forEach((id) => {
    const el = document.getElementById(id);
    if (el) el.disabled = v;
  });
  document.querySelectorAll('#accountsList [data-toggle], #accountsList [data-action]').forEach((el) => { el.disabled = v || el.dataset.locked === 'true'; });
  if (msg !== undefined) {
    const t = document.getElementById('toast');
    t.textContent = msg || '';
    t.style.color = isErr ? 'var(--vscode-errorForeground, #f48771)' : 'var(--muted)';
  }
}

function send(type, payload, loadingMsg) {
  if (busy) return;
  setBusy(true, loadingMsg || 'Working...');
  vscode.postMessage({ type, ...(payload || {}) });
}

document.querySelectorAll('.tab').forEach((btn) => {
  btn.addEventListener('click', () => switchTab(btn.dataset.tab));
});

document.getElementById('masterSwitch').addEventListener('change', (e) => {
  const enabled = Boolean(e.target.checked);
  send('toggleMaster', { enabled }, enabled ? 'Enabling MoonAGY...' : 'Disabling MoonAGY...');
});
document.getElementById('btnModelsRefresh').addEventListener('click', () => send('refreshAllModels', {}, 'Scanning for new models...'));
document.getElementById('btnRestart').addEventListener('click', () => send('gatewayRestart', {}, 'Restarting Gateway...'));
document.getElementById('btnSettingsRestart').addEventListener('click', () => send('gatewayRestart', {}, 'Restarting Gateway...'));
document.getElementById('btnChatgptLogin').addEventListener('click', () => send('chatgptLogin', {}, 'Opening ChatGPT sign-in...'));
document.getElementById('btnDetectLocal').addEventListener('click', () => send('detectLocal', {}, 'Scanning Local LLMs...'));
document.getElementById('btnSearchAiOpenSettings').addEventListener('click', () => switchTab('settings'));
document.getElementById('btnSearchAiAdd').addEventListener('click', () => send('searchAiToggleModel', { action: 'add' }, 'Syncing Google Search AI Mode...'));
document.getElementById('btnSearchAiRemove').addEventListener('click', () => send('searchAiToggleModel', { action: 'remove' }, 'Removing Google Search AI Mode...'));
document.getElementById('btnSearchAiSync').addEventListener('click', () => send('searchAiToggleModel', { action: 'add' }, 'Syncing Google Search AI Mode...'));
document.getElementById('btnSearchAiSave').addEventListener('click', () => {
  send('searchAiSaveSettings', {
    cdpUrl: document.getElementById('searchAiCdpUrl').value,
    backgroundTab: document.getElementById('searchAiBgTab').checked,
    emulateTools: document.getElementById('searchAiEmulateTools').checked,
  }, 'Saving Browser Bridge settings...');
});
document.getElementById('btnSearchAiCheck').addEventListener('click', () => {
  send('searchAiCheckChrome', {
    cdpUrl: document.getElementById('searchAiCdpUrl').value,
  }, 'Checking Chrome Remote Debugging...');
});
document.getElementById('btnSearchAiLaunchVisible').addEventListener('click', () => {
  send('searchAiLaunchChrome', {
    cdpUrl: document.getElementById('searchAiCdpUrl').value,
    headless: false,
  }, 'Launching dedicated Chrome...');
});
document.getElementById('btnSearchAiLaunchHeadless').addEventListener('click', () => {
  send('searchAiLaunchChrome', {
    cdpUrl: document.getElementById('searchAiCdpUrl').value,
    headless: true,
  }, 'Starting headless Chrome...');
});
document.getElementById('modelsFilter').addEventListener('input', () => {
  if (lastState) renderModels(lastState);
});
document.getElementById('btnToggleClaudeKey').addEventListener('click', () => {
  const input = document.getElementById('claudeApiKeyInput');
  const show = input.type === 'password';
  input.type = show ? 'text' : 'password';
  document.getElementById('claudeEyeOpenIcon').classList.toggle('hidden', show);
  document.getElementById('claudeEyeOffIcon').classList.toggle('hidden', !show);
  const btn = document.getElementById('btnToggleClaudeKey');
  btn.title = show ? 'Hide API Key' : 'Show API Key';
  btn.setAttribute('aria-label', btn.title);
});
document.getElementById('btnSaveClaudeKey').addEventListener('click', () => {
  const input = document.getElementById('claudeApiKeyInput');
  const apiKey = input.value;
  input.value = '';
  send('claudeSaveKey', { apiKey }, 'Verifying & syncing Claude API Key...');
});
document.getElementById('btnRefreshClaudeModels').addEventListener('click', () => {
  send('claudeRefreshModels', {}, 'Refreshing Claude models...');
});
document.getElementById('btnToggleApiKey').addEventListener('click', () => {
  const input = document.getElementById('apiKeyInput');
  const show = input.type === 'password';
  input.type = show ? 'text' : 'password';
  document.getElementById('eyeOpenIcon').classList.toggle('hidden', show);
  document.getElementById('eyeOffIcon').classList.toggle('hidden', !show);
  const btn = document.getElementById('btnToggleApiKey');
  btn.title = show ? 'Hide API Key' : 'Show API Key';
  btn.setAttribute('aria-label', btn.title);
});
document.getElementById('connectGemini').addEventListener('click', () => send('connectGemini', {}, 'Connecting Gemini Chat...'));
const field = id => document.getElementById(id);
const isCustom = () => ['custom','flyrouter'].includes(field('presetInput').value);
function resetProvider() {
  const fly = field('presetInput').value === 'flyrouter';
  field('customFields').classList.toggle('hidden', !isCustom());
  field('customChecks').classList.toggle('hidden', !isCustom());
  field('customModels').replaceChildren();
  field('customAlias').value = field('apiKeyInput').value = '';
  field('apiKeyInput').type = 'password';
  field('modelInput').placeholder = isCustom() ? 'Model IDs, comma-separated' : 'Optional: leave blank for preset default';
  field('modelInput').value = fly ? 'deepseek-v4.1-flash-1214-free' : '';
  field('customName').value = fly ? 'FlyRouter' : '';
  field('customUrl').value = fly ? 'https://api.flyrouter.ai/v1' : '';
  field('customApi').value = 'openai-compatible';
  for (const id of ['customName','customUrl','customApi']) field(id).disabled = fly;
}
field('presetInput').onchange = resetProvider;
field('customUrl').oninput = () => { field('apiKeyInput').value = ''; field('customModels').replaceChildren(); };
field('parseCurl').onclick = () => {
  send('customProvider', {action:'parse', curl:field('curlText').value}, 'Parsing locally...');
  field('curlText').value = '';
};
function customAction(action) {
  send('customProvider', {action, preset:field('presetInput').value, name:field('customName').value, api:field('customApi').value,
    baseUrl:field('customUrl').value, apiKey:field('apiKeyInput').value, model:field('modelInput').value, alias:field('customAlias').value}, 'Processing provider...');
}
field('fetchCustom').onclick = () => customAction('models');
field('testCustom').onclick = () => customAction('test');
field('toolsCustom').onclick = () => customAction('test-tools');
const selectedIds = () => new Set(field('modelInput').value.split(',').map(s => s.trim()).filter(Boolean));
field('modelInput').oninput = () => {
  const selected = selectedIds();
  field('customModels').querySelectorAll('input').forEach(box => { box.checked = selected.has(box.value); });
};
function customResult(msg) {
  if (msg.saved) { field('apiKeyInput').value = ''; return; }
  if (msg.fields) {
    const f = msg.fields;
    field('presetInput').value = f.baseUrl === 'https://api.flyrouter.ai/v1' && f.api === 'openai-compatible' ? 'flyrouter' : 'custom';
    resetProvider();
    field('customName').value = f.name;
    field('customUrl').value = f.baseUrl;
    field('customApi').value = f.api;
    field('apiKeyInput').value = f.apiKey;
    field('modelInput').value = f.model;
    field('curlPanel').open = false;
  }
  if (msg.ids?.length) {
    const list = field('customModels'), selected = selectedIds();
    list.replaceChildren();
    for (const id of msg.ids) {
      const label = document.createElement('label'), box = document.createElement('input');
      box.type = 'checkbox'; box.value = id; box.checked = selected.has(id);
      box.onchange = () => {
        const ids = selectedIds();
        if (box.checked) ids.add(id); else ids.delete(id);
        field('modelInput').value = [...ids].join(', ');
      };
      label.append(box, ' ' + id); list.append(label);
    }
  }
  setBusy(false, msg.toast);
}
document.getElementById('btnAddProvider').addEventListener('click', () => {
  if (isCustom()) return customAction('save');
  const preset = document.getElementById('presetInput').value;
  const model = document.getElementById('modelInput').value;
  const apiKey = document.getElementById('apiKeyInput').value;
  send('addProvider', { preset, model, apiKey }, 'Adding provider...');
  document.getElementById('apiKeyInput').value = '';
});

function renderModels(state) {
  const ov = state.overview || {};
  const doc = state.doctor || {};
  const providers = Array.isArray(state.providers) ? state.providers : [];
  const liveModels = Array.isArray(ov.liveModels) ? ov.liveModels : [];
  const syncedKeys = Array.isArray(doc.syncedKeys) ? doc.syncedKeys : [];

  document.getElementById('modelsCount').textContent = liveModels.length + ' live / ' + syncedKeys.length + ' synced';
  const query = (document.getElementById('modelsFilter').value || '').trim().toLowerCase();
  const listEl = document.getElementById('modelsList');
  const rows = [];
  providers.forEach((p) => {
    const pName = String(p.name || p.id || '');
    (p.models || []).forEach((m) => {
      const mLabel = String(m.label || m.id || '');
      if (query && !mLabel.toLowerCase().includes(query) && !pName.toLowerCase().includes(query) && !String(m.id || '').toLowerCase().includes(query)) {
        return;
      }
      rows.push(
        '<div class="item"><div><div class="mono">' + esc(mLabel) + '</div><div class="muted">' + esc(pName) + '</div></div>' +
        '<div class="item-actions">' +
        '<label class="switch" title="' + (m.enabled ? 'Enabled — click to disable' : 'Disabled — click to enable') + '">' +
        '<input type="checkbox" data-provider="' + esc(p.id) + '" data-model="' + esc(m.id) + '" ' + (m.enabled ? 'checked' : '') + ' />' +
        '<span class="slider"></span></label>' +
        '<button type="button" class="icon-btn account-move" title="Test model" aria-label="Test model" data-test-provider="' + esc(p.id) + '" data-test-model="' + esc(m.id) + '">' +
        '<svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' +
        '<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg></button>' +
        '<button type="button" class="icon-btn" title="Delete model" data-del-provider="' + esc(p.id) + '" data-del-model="' + esc(m.id) + '">' +
        '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' +
        '<polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/>' +
        '<path d="M10 11v6"/><path d="M14 11v6"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/></svg></button>' +
        '</div></div>'
      );
    });
  });
  if (rows.length) {
    listEl.innerHTML = rows.join('');
    listEl.querySelectorAll('input[type="checkbox"]').forEach((cb) => {
      cb.addEventListener('change', () => {
        send('toggleModel', { providerId: cb.dataset.provider, modelId: cb.dataset.model, enabled: cb.checked }, 'Updating model...');
      });
    });
    listEl.querySelectorAll('button[data-test-model]').forEach((btn) => {
      btn.addEventListener('click', () => {
        send('testModel', { providerId: btn.dataset.testProvider, modelId: btn.dataset.testModel }, 'Testing ' + btn.dataset.testModel + '...');
      });
    });
    listEl.querySelectorAll('button[data-del-model]').forEach((btn) => {
      btn.addEventListener('click', () => {
        send('deleteModel', { providerId: btn.dataset.delProvider, modelId: btn.dataset.delModel }, 'Deleting model...');
      });
    });
  } else if (query) {
    listEl.innerHTML = '<div class="muted">No models match "' + esc(query) + '".</div>';
  } else if (syncedKeys.length) {
    listEl.innerHTML = '<div>' + syncedKeys.map((k) => '<span class="chip mono">' + esc(k) + '</span>').join('') + '</div><div class="muted">Start or Restart Gateway to toggle individual models.</div>';
  } else {
    listEl.innerHTML = '<div class="muted">No models yet. Open the Overview tab to add one.</div>';
  }
}

function render(state) {
  lastState = state;
  const ov = state.overview || {};
  const doc = state.doctor || {};
  const env = state.env || {};
  const autoEnabled = state.autoEnabled !== false;
  const providers = Array.isArray(state.providers) ? state.providers : [];

  document.getElementById('masterSwitch').checked = autoEnabled;

  const gw = document.getElementById('gwBadge');
  gw.className = 'badge ' + (ov.online ? 'ok' : 'err');
  gw.textContent = ov.online ? 'ONLINE' : 'OFFLINE';

  const eb = document.getElementById('envBadge');
  eb.className = 'badge ' + (env.envEnabled ? 'ok' : 'warn');
  eb.textContent = env.envEnabled ? 'ENABLED' : 'DISABLED';

  const liveModels = Array.isArray(ov.liveModels) ? ov.liveModels : [];
  const syncedKeys = Array.isArray(doc.syncedKeys) ? doc.syncedKeys : [];
  const alerts = [];
  if (!autoEnabled) {
    alerts.push('<div class="banner">MoonAGY is OFF. Turn on the switch above to auto-start Gateway and routing.</div>');
  } else {
    if (env.envEnabled && !state.processEnvReady) {
      alerts.push('<div class="banner" style="display:flex;justify-content:space-between;align-items:center;gap:6px"><span>Windows routing &amp; <span class="mono">GEMINI_API_KEY</span> are set. Restart Antigravity once to apply.</span><button type="button" id="btnRelaunchIde" class="btn primary" style="flex-shrink:0">Restart</button></div>');
    }
    if (!ov.online) {
      alerts.push('<div class="banner err">Gateway is offline. Starting automatically...</div>');
    }
  }
  document.getElementById('alerts').innerHTML = alerts.join('');
  const relaunchBtn = document.getElementById('btnRelaunchIde');
  if (relaunchBtn) {
    relaunchBtn.addEventListener('click', () => send('relaunchAntigravity', {}, 'Restarting Antigravity...'));
  }

  renderModels(state);

  const searchAi = state.searchAi || {};
  const saSummary = searchAi.summary || {};
  const saSettings = searchAi.settings || {};
  const saChrome = searchAi.chrome || null;
  const saBadge = document.getElementById('searchAiBadge');
  saBadge.className = 'badge ' + (saSummary.added ? (saSummary.enabled ? 'ok' : 'warn') : 'warn');
  saBadge.textContent = saSummary.added ? (saSummary.enabled ? 'ADDED' : 'DISABLED') : 'NOT ADDED';
  document.getElementById('btnSearchAiAdd').textContent = saSummary.added ? 'Sync Model' : 'Add Model to Picker';
  document.getElementById('btnSearchAiRemove').classList.toggle('hidden', !saSummary.added);
  document.getElementById('searchAiSummaryText').textContent = saSummary.added
    ? ('Synced as ' + (saSummary.alias || 'google-search-ai') + ' -> ' + (saSummary.baseUrl || 'http://127.0.0.1:9222') + '. Configure Chrome Remote Debugging in Settings.')
    : 'Add Google Search AI Mode to the Antigravity model picker and configure Chrome Browser Bridge in Settings.';

  const cdpInput = document.getElementById('searchAiCdpUrl');
  if (document.activeElement !== cdpInput) {
    cdpInput.value = saSettings.cdpUrl || 'http://127.0.0.1:9222';
  }
  document.getElementById('searchAiBgTab').checked = saSettings.backgroundTab !== false;
  document.getElementById('searchAiEmulateTools').checked = saSettings.emulateTools !== false;

  const chromeBadge = document.getElementById('chromeStatusBadge');
  const chromeDetail = document.getElementById('chromeStatusDetail');
  if (!saChrome) {
    chromeBadge.className = 'badge info';
    chromeBadge.textContent = 'UNCHECKED';
    chromeDetail.textContent = 'Click Check Chrome to verify Remote Debugging on ' + (saSettings.cdpUrl || 'http://127.0.0.1:9222') + '.';
  } else if (saChrome.ok) {
    chromeBadge.className = 'badge ok';
    chromeBadge.textContent = 'CHROME READY';
    chromeDetail.textContent = 'Connected to ' + (saChrome.browser || 'Chrome') + (saChrome.protocolVersion ? (' (CDP ' + saChrome.protocolVersion + ')') : '') + '.';
  } else {
    chromeBadge.className = 'badge err';
    chromeBadge.textContent = 'NOT CONNECTED';
    chromeDetail.textContent = saChrome.error || 'Chrome Remote Debugging is not reachable.';
  }

  const chatgpt = state.chatgpt;
  const accs = Array.isArray(chatgpt?.accounts) ? chatgpt.accounts : [];
  const usageById = chatgpt?.usageById || {};
  const fmtQuota = (u) => {
    if (!u || u.status !== 'ok') return '';
    if (u.limitReached) return ' · 0% (limit)';
    const qs = u.quotas && typeof u.quotas === 'object' ? Object.values(u.quotas) : [];
    if (!qs.length) return '';
    const w = qs.reduce((min, cur) => (Number(cur.remainingPct) < Number(min.remainingPct) ? cur : min), qs[0]);
    const pct = Math.max(0, Math.min(100, Math.round(Number(w.remainingPct))));
    let reset = '';
    if (w.resetAt) {
      const diffMs = Date.parse(w.resetAt) - Date.now();
      if (diffMs > 0) {
        const mins = Math.ceil(diffMs / 60000);
        reset = mins >= 60 ? ' ' + Math.floor(mins / 60) + 'h' + (mins % 60 ? (mins % 60) + 'm' : '') : ' ' + mins + 'm';
      }
    }
    return ' · ' + pct + '%' + (reset ? ' (' + reset.trim() + ')' : '');
  };
  const list = document.getElementById('accountsList');
  const markup = accs.length ? accs.map((a, index) => {
    const id = esc(a.id);
    const move = (direction, label, icon, locked) => '<button type="button" class="icon-btn account-move" title="' + label + '" aria-label="' + label + '" data-action="chatgptMove" data-account="' + id + '" data-direction="' + direction + '" data-locked="' + locked + '" ' + (locked ? 'disabled' : '') + '>' + icon + '</button>';
    const chevron = (d) => '<svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="' + d + '"/></svg>';
    const arrows = accs.length > 1 ? move('up', 'Move up', chevron('M3 7.5 6 4.5 9 7.5'), index === 0) + move('down', 'Move down', chevron('M3 4.5 6 7.5 9 4.5'), index === accs.length - 1) : '';
    const quotaText = fmtQuota(usageById[a.id]);
    return '<div class="item account-row"><div class="account-name"><b>' + esc(a.email || a.id) + '</b><div class="muted">' + esc(a.planType || a.status) + (a.active && !a.disabled ? ' · Active' : '') + esc(quotaText) + '</div></div>' +
      '<div class="item-actions">' + arrows + '<label class="switch"><input type="checkbox" aria-label="Enable ' + esc(a.email || a.id) + '" data-toggle="' + id + '" ' + (!a.disabled ? 'checked' : '') + '><span class="slider"></span></label>' +
      '<button type="button" class="icon-btn account-activate ' + (a.active && !a.disabled ? 'account-active' : '') + '" title="' + (a.disabled ? 'Enable account first' : a.active ? 'Active account' : 'Make active') + '" aria-label="Make active" aria-pressed="' + Boolean(a.active && !a.disabled) + '" data-action="chatgptActivate" data-account="' + id + '" data-locked="' + Boolean(a.active || a.disabled) + '" ' + (a.active || a.disabled ? 'disabled' : '') + '><svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="' + (a.active && !a.disabled ? 'currentColor' : 'none') + '" stroke="currentColor" stroke-width="2"><path d="m12 2 3 6 7 1-5 5 1 7-6-3-6 3 1-7-5-5 7-1z"/></svg></button>' +
      '<button type="button" class="icon-btn" title="Remove account" aria-label="Remove account" data-action="chatgptRemove" data-account="' + id + '"><svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18M8 6V4h8v2m3 0-1 14H6L5 6m5 4v6m4-6v6"/></svg></button></div></div>';
  }).join('') : chatgpt ? 'No ChatGPT accounts connected.' : 'ChatGPT accounts are unavailable. Check the Gateway.';
  if (markup !== accountMarkup) {
    list.innerHTML = markup;
    accountMarkup = markup;
    list.querySelectorAll('[data-toggle]').forEach((el) => el.addEventListener('change', () => {
      const enabled = el.checked;
      el.checked = el.defaultChecked;
      send('chatgptToggle', { accountId: el.dataset.toggle, enabled });
    }));
    list.querySelectorAll('[data-action]').forEach((el) => el.addEventListener('click', () => send(el.dataset.action, { accountId: el.dataset.account, direction: el.dataset.direction })));
  }
  const poolButton = document.getElementById('poolSettings');
  const roundRobin = chatgpt?.pool?.strategy === 'round-robin';
  poolButton.classList.toggle('hidden', accs.length < 2);
  poolButton.dataset.nextStrategy = roundRobin ? 'fill-first' : 'round-robin';
  poolButton.title = roundRobin ? 'Round robin · Switch to Fill first' : 'Fill first · Switch to Round robin';
  poolButton.setAttribute('aria-label', poolButton.title);
  document.getElementById('fillFirstIcon').classList.toggle('hidden', roundRobin);
  document.getElementById('roundRobinIcon').classList.toggle('hidden', !roundRobin);

  const claude = providers.find((p) => (p.id || p.name) === 'anthropic');
  const claudeModels = Array.isArray(claude?.models) ? claude.models : [];
  const claudeEnabled = claudeModels.filter((m) => m.enabled !== false).length;
  const claudeConfigured = Boolean(claude && (claude.hasApiKey || claude.maskedApiKey));
  const claudeBadge = document.getElementById('claudeBadge');
  claudeBadge.className = 'badge ' + (claudeConfigured ? 'ok' : 'warn');
  claudeBadge.textContent = claudeConfigured ? 'CONNECTED' : 'NOT SET';
  document.getElementById('claudeStatus').textContent = claudeConfigured
    ? ('Connected (' + (claude.maskedApiKey || 'saved') + ') · ' + claudeEnabled + '/' + claudeModels.length + ' models enabled')
    : 'Not configured. Enter an Anthropic Console API key to add Claude models.';
  document.getElementById('btnSaveClaudeKey').textContent = claudeConfigured ? 'Update & Sync' : 'Add & Sync';
  document.getElementById('btnRefreshClaudeModels').classList.toggle('hidden', !claudeConfigured);
}

window.addEventListener('message', (ev) => {
  const msg = ev.data || {};
  if (msg.type === 'customResult') return customResult(msg);
  if (msg.type === 'state') {
    if (msg.isAuto && busy) return;
    if (msg.state) render(msg.state);
    if (!msg.isAuto) {
      setBusy(false, msg.toast || '', Boolean(msg.isErr));
    }
  }
});

document.getElementById('poolSettings').addEventListener('click', (e) => {
  send('chatgptPool', { strategy: e.currentTarget.dataset.nextStrategy });
});
send('loadState', {}, 'Loading...');
</script>
</body>
</html>`;
}

function activate(context) {
  const statusBarItem = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 100);
  statusBarItem.command = 'moonagy.open';
  statusBarItem.text = '$(server) MoonAGY';
  statusBarItem.show();

  const provider = new MoonAgyViewProvider(statusBarItem, context);

  const statusTimer = setInterval(() => {
    getState(context).then((s) => provider.updateStatusBar(s)).catch(() => {});
  }, 15000);

  context.subscriptions.push(
    statusBarItem,
    { dispose: () => clearInterval(statusTimer) },
    vscode.window.registerWebviewViewProvider('moonagyView', provider),
    vscode.commands.registerCommand('moonagy.open', () => {
      vscode.commands.executeCommand('moonagyView.focus');
    }),
    vscode.commands.registerCommand('moonagy.restartGateway', async () => {
      try {
        await ensureReady(context, true);
        await restartGateway();
        await provider.pushState('MoonAGY Gateway restarted!');
        vscode.window.showInformationMessage('MoonAGY: Gateway restarted.');
      } catch (err) {
        vscode.window.showErrorMessage(`MoonAGY: ${err && err.message ? err.message : String(err)}`);
      }
    }),
  );

  ensureReady(context)
    .then(() => {
      httpJson('/api/v1/providers/refresh', 'POST', {}, 20000)
        .then((res) => {
          if (res.ok && res.data && res.data.addedCount > 0) {
            return provider.pushState(`Auto-added ${res.data.addedCount} new model(s)!`);
          }
          return null;
        })
        .catch(() => {});
      return getState(context);
    })
    .then((s) => provider.updateStatusBar(s))
    .catch(() => {});
}

function deactivate() {}

module.exports = { activate, deactivate };
