'use strict';

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const SEARCH_AI_PROVIDER_ID = 'google-search-ai';
const SEARCH_AI_PROVIDER_NAME = 'Google Search AI Mode';
const SEARCH_AI_MODEL_ID = 'google-search-ai-mode';
const SEARCH_AI_MODEL_ALIAS = 'google-search-ai';
const DEFAULT_SEARCH_AI_SETTINGS = Object.freeze({
  cdpUrl: 'http://127.0.0.1:9222',
  backgroundTab: true,
  emulateTools: true,
});

function normalizeSearchAiSettings(raw) {
  const src = raw && typeof raw === 'object' ? raw : {};
  let cdpUrl = String(src.cdpUrl || DEFAULT_SEARCH_AI_SETTINGS.cdpUrl).trim();
  if (!cdpUrl) {
    cdpUrl = DEFAULT_SEARCH_AI_SETTINGS.cdpUrl;
  }
  cdpUrl = cdpUrl.replace(/\/+$/, '');

  let parsed;
  try {
    parsed = new URL(cdpUrl);
  } catch {
    throw new Error('Invalid Chrome Remote Debugging URL');
  }
  if (parsed.protocol !== 'http:') {
    throw new Error('Chrome Remote Debugging URL must use http://');
  }
  const host = parsed.hostname.toLowerCase();
  if (host !== '127.0.0.1' && host !== 'localhost' && host !== '[::1]' && host !== '::1') {
    throw new Error('Chrome Remote Debugging URL must target loopback (127.0.0.1, localhost, or ::1)');
  }
  if (!parsed.port) {
    throw new Error('Chrome Remote Debugging URL must include a port (e.g. http://127.0.0.1:9222)');
  }

  return {
    cdpUrl: `${parsed.protocol}//${parsed.host}`,
    backgroundTab: src.backgroundTab !== false,
    emulateTools: src.emulateTools !== false,
  };
}

function getSearchAiSummary(providers) {
  const list = Array.isArray(providers) ? providers : [];
  const prov = list.find((p) => p && p.id === SEARCH_AI_PROVIDER_ID) || null;
  if (!prov) {
    return {
      added: false,
      enabled: false,
      modelId: SEARCH_AI_MODEL_ID,
      alias: SEARCH_AI_MODEL_ALIAS,
      baseUrl: DEFAULT_SEARCH_AI_SETTINGS.cdpUrl,
    };
  }
  const model = Array.isArray(prov.models) && prov.models.length > 0 ? prov.models[0] : null;
  return {
    added: true,
    enabled: prov.enabled !== false && (!model || model.enabled !== false),
    modelId: (model && model.id) || SEARCH_AI_MODEL_ID,
    alias: (model && model.alias) || SEARCH_AI_MODEL_ALIAS,
    baseUrl: prov.baseUrl || DEFAULT_SEARCH_AI_SETTINGS.cdpUrl,
  };
}

function buildSearchAiProvider(settings) {
  const norm = normalizeSearchAiSettings(settings);
  return {
    id: SEARCH_AI_PROVIDER_ID,
    name: SEARCH_AI_PROVIDER_NAME,
    enabled: true,
    api: 'openai-compatible',
    baseUrl: norm.cdpUrl,
    auth: 'none',
    source: 'manual',
    models: [
      {
        id: SEARCH_AI_MODEL_ID,
        alias: SEARCH_AI_MODEL_ALIAS,
        name: SEARCH_AI_PROVIDER_NAME,
        enabled: true,
        inputs: ['text'],
        reasoning: false,
        contextWindow: 32000,
        maxTokens: 8192,
        defaultMaxOut: 4096,
        supportsTools: true,
        emulatedTools: norm.emulateTools ? ['read_file', 'list_directory'] : [],
      },
    ],
  };
}

async function upsertSearchAiProvider({ settings, httpJson, ensureGatewayOnline }) {
  const norm = normalizeSearchAiSettings(settings);
  if (typeof ensureGatewayOnline === 'function') {
    await ensureGatewayOnline();
  }
  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 8000);
  if (!cfgRes.ok || !cfgRes.data || typeof cfgRes.data !== 'object') {
    throw new Error((cfgRes.data && cfgRes.data.error) || `Failed to load Gateway config (HTTP ${cfgRes.status})`);
  }

  const cfg = { ...cfgRes.data };
  const providers = Array.isArray(cfg.providers) ? [...cfg.providers] : [];
  const nextProvider = buildSearchAiProvider(norm);
  const idx = providers.findIndex((p) => p && p.id === SEARCH_AI_PROVIDER_ID);
  if (idx >= 0) {
    providers[idx] = nextProvider;
  } else {
    providers.push(nextProvider);
  }
  cfg.providers = providers;

  const saveRes = await httpJson('/api/v1/config', 'PUT', cfg, 10000);
  if (!saveRes.ok) {
    throw new Error((saveRes.data && saveRes.data.error) || `Failed to save Gateway config (HTTP ${saveRes.status})`);
  }

  const syncRes = await httpJson('/api/v1/antigravity/sync', 'POST', { action: 'apply' }, 15000);
  if (!syncRes.ok) {
    throw new Error((syncRes.data && syncRes.data.error) || `Failed to sync Antigravity (HTTP ${syncRes.status})`);
  }

  return { provider: nextProvider, settings: norm };
}

async function removeSearchAiProvider({ httpJson, ensureGatewayOnline }) {
  if (typeof ensureGatewayOnline === 'function') {
    await ensureGatewayOnline();
  }
  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 8000);
  if (!cfgRes.ok || !cfgRes.data || typeof cfgRes.data !== 'object') {
    throw new Error((cfgRes.data && cfgRes.data.error) || `Failed to load Gateway config (HTTP ${cfgRes.status})`);
  }

  const cfg = { ...cfgRes.data };
  const providers = Array.isArray(cfg.providers) ? cfg.providers : [];
  cfg.providers = providers.filter((p) => !p || p.id !== SEARCH_AI_PROVIDER_ID);

  const saveRes = await httpJson('/api/v1/config', 'PUT', cfg, 10000);
  if (!saveRes.ok) {
    throw new Error((saveRes.data && saveRes.data.error) || `Failed to save Gateway config (HTTP ${saveRes.status})`);
  }

  const syncRes = await httpJson('/api/v1/antigravity/sync', 'POST', { action: 'apply' }, 15000);
  if (!syncRes.ok) {
    throw new Error((syncRes.data && syncRes.data.error) || `Failed to sync Antigravity (HTTP ${syncRes.status})`);
  }

  return { removed: true };
}

function defaultDevToolsActivePortPath() {
  if (process.platform === 'win32') {
    const localAppData = process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local');
    return path.join(localAppData, 'Google', 'Chrome', 'User Data', 'DevToolsActivePort');
  }
  if (process.platform === 'darwin') {
    return path.join(os.homedir(), 'Library', 'Application Support', 'Google', 'Chrome', 'DevToolsActivePort');
  }
  return path.join(os.homedir(), '.config', 'google-chrome', 'DevToolsActivePort');
}

function readDevToolsActivePort(activePortPath = defaultDevToolsActivePortPath()) {
  try {
    const raw = fs.readFileSync(activePortPath, 'utf8');
    const lines = raw.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
    if (lines.length >= 2 && /^\d+$/.test(lines[0]) && lines[1].startsWith('/devtools/browser/')) {
      return { port: lines[0], wsPath: lines[1] };
    }
  } catch {
    // Missing or unreadable DevToolsActivePort file.
  }
  return null;
}

async function checkChromeRemoteDebugging(cdpUrl, fetchFn = globalThis.fetch, opts = {}) {
  let norm;
  try {
    norm = normalizeSearchAiSettings({ cdpUrl });
  } catch (err) {
    return { ok: false, error: err && err.message ? err.message : String(err) };
  }
  const targetPort = new URL(norm.cdpUrl).port;

  try {
    const res = await fetchFn(`${norm.cdpUrl}/json/version`, {
      redirect: 'error',
      signal: AbortSignal.timeout(2500),
    });
    if (res && res.status === 404) {
      const active = readDevToolsActivePort(opts.activePortPath);
      if (active && active.port === targetPort) {
        return {
          ok: true,
          browser: 'Chrome (DevTools for Agents)',
          protocolVersion: 'WebSocket',
          wsPath: active.wsPath,
        };
      }
      return { ok: false, error: 'Chrome DevTools HTTP 404 (DevToolsActivePort missing or port mismatch)' };
    }
    if (!res || !res.ok) {
      return { ok: false, error: `Chrome DevTools HTTP ${res ? res.status : 'error'}` };
    }
    const data = await res.json();
    return {
      ok: true,
      browser: (data && data.Browser) || 'Chrome',
      protocolVersion: (data && data['Protocol-Version']) || '',
    };
  } catch (err) {
    return {
      ok: false,
      error: (err && err.message) || 'Cannot reach Chrome Remote Debugging endpoint',
    };
  }
}

module.exports = {
  SEARCH_AI_PROVIDER_ID,
  SEARCH_AI_PROVIDER_NAME,
  SEARCH_AI_MODEL_ID,
  SEARCH_AI_MODEL_ALIAS,
  DEFAULT_SEARCH_AI_SETTINGS,
  normalizeSearchAiSettings,
  getSearchAiSummary,
  upsertSearchAiProvider,
  removeSearchAiProvider,
  checkChromeRemoteDebugging,
};
