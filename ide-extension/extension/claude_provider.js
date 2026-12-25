const ANTHROPIC_PROVIDER_ID = 'anthropic';
const ANTHROPIC_PROVIDER_NAME = 'Anthropic';
const ANTHROPIC_API = 'anthropic-messages';
const ANTHROPIC_BASE_URL = 'https://api.anthropic.com';
const ANTHROPIC_AUTH = 'apiKey';
const DEFAULT_CLAUDE_MODEL = 'claude-sonnet-5-6';

function isMaskedSecret(value) {
  const s = String(value || '').trim();
  return !s || s.includes('••••') || s === '[REDACTED]';
}

function buildClaudeModelConfig(id, name) {
  return {
    id,
    alias: String(id).toLowerCase().replace(/\//g, '-'),
    name: name || id,
    enabled: true,
    inputs: ['text'],
    reasoning: true,
    contextWindow: id === DEFAULT_CLAUDE_MODEL ? 1000000 : 200000,
    maxTokens: id === DEFAULT_CLAUDE_MODEL ? 128000 : 64000,
    defaultMaxOut: 16384,
    supportsTools: true,
    thinking: {
      mode: 'anthropic-adaptive',
      efforts: ['low', 'medium', 'high'],
      defaultLevel: 'high',
    },
  };
}

function mergeDiscoveredModels(existingModels, discoveredModels) {
  const existing = Array.isArray(existingModels) ? existingModels.map((m) => ({ ...m })) : [];
  const seen = new Set(existing.map((m) => m.id).filter(Boolean));
  let added = 0;

  for (const dm of Array.isArray(discoveredModels) ? discoveredModels : []) {
    const id = String(dm && dm.id ? dm.id : '').trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    const name = String(dm && dm.name ? dm.name : '').trim() || id;
    existing.push(buildClaudeModelConfig(id, name));
    added += 1;
  }

  if (existing.length === 0) {
    existing.push(buildClaudeModelConfig(DEFAULT_CLAUDE_MODEL, DEFAULT_CLAUDE_MODEL));
    added += 1;
  }

  return { models: existing, added };
}

function findAnthropicProvider(providers) {
  if (!Array.isArray(providers)) return null;
  return providers.find((p) => (p.id || p.name) === ANTHROPIC_PROVIDER_ID) || null;
}

function getClaudeProviderSummary(providers) {
  const prov = findAnthropicProvider(providers);
  if (!prov) {
    return { configured: false, enabled: false, maskedApiKey: '', totalModels: 0, enabledModels: 0 };
  }
  const models = Array.isArray(prov.models) ? prov.models : [];
  const maskedApiKey = String(prov.maskedApiKey || prov.apiKey || '').trim();
  return {
    configured: Boolean(prov.hasApiKey || maskedApiKey),
    enabled: prov.enabled !== false,
    maskedApiKey,
    totalModels: models.length,
    enabledModels: models.filter((m) => m.enabled !== false).length,
  };
}

async function discoverAnthropicModels(httpJson, apiKey) {
  const res = await httpJson(
    '/api/v1/providers/models',
    'POST',
    {
      providerId: ANTHROPIC_PROVIDER_ID,
      baseUrl: ANTHROPIC_BASE_URL,
      api: ANTHROPIC_API,
      auth: ANTHROPIC_AUTH,
      apiKey: apiKey || '',
    },
    18000,
  );
  if (!res.ok || res.data?.ok === false) {
    throw new Error(res.data?.error || `Failed to verify Claude API Key (HTTP ${res.status})`);
  }
  return Array.isArray(res.data?.models) ? res.data.models : [];
}

async function saveClaudeApiKey(apiKey, { httpJson, ensureGatewayOnline }) {
  const key = String(apiKey || '').trim();
  if (!key) {
    throw new Error('Please enter a Claude (Anthropic) API Key');
  }
  if (isMaskedSecret(key)) {
    throw new Error('Please enter a real API key, not a masked placeholder');
  }

  if (ensureGatewayOnline) {
    await ensureGatewayOnline();
  }

  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 4000);
  if (!cfgRes.ok || !cfgRes.data) {
    throw new Error('Gateway is offline or config is unavailable');
  }
  const cfg = cfgRes.data.config || cfgRes.data;
  const providers = Array.isArray(cfg.providers) ? cfg.providers : [];

  const discovered = await discoverAnthropicModels(httpJson, key);
  const existing = findAnthropicProvider(providers);
  const { models, added } = mergeDiscoveredModels(existing ? existing.models : [], discovered);

  if (existing) {
    existing.name = existing.name || ANTHROPIC_PROVIDER_NAME;
    existing.enabled = true;
    existing.api = ANTHROPIC_API;
    existing.baseUrl = ANTHROPIC_BASE_URL;
    existing.auth = ANTHROPIC_AUTH;
    existing.apiKey = key;
    existing.models = models;
  } else {
    providers.push({
      id: ANTHROPIC_PROVIDER_ID,
      name: ANTHROPIC_PROVIDER_NAME,
      enabled: true,
      api: ANTHROPIC_API,
      baseUrl: ANTHROPIC_BASE_URL,
      auth: ANTHROPIC_AUTH,
      apiKey: key,
      source: 'manual',
      models,
    });
  }
  cfg.providers = providers;

  const putRes = await httpJson('/api/v1/config?sync=1', 'PUT', cfg, 10000);
  if (!putRes.ok || putRes.data?.ok === false) {
    throw new Error(putRes.data?.error || `Failed to save Claude API Key (HTTP ${putRes.status})`);
  }

  return {
    updated: Boolean(existing),
    addedModels: added,
    totalModels: models.length,
    synced: Boolean(putRes.data?.synced),
  };
}

async function refreshClaudeModels({ httpJson, ensureGatewayOnline }) {
  if (ensureGatewayOnline) {
    await ensureGatewayOnline();
  }

  const cfgRes = await httpJson('/api/v1/config', 'GET', null, 4000);
  if (!cfgRes.ok || !cfgRes.data) {
    throw new Error('Gateway is offline or config is unavailable');
  }
  const cfg = cfgRes.data.config || cfgRes.data;
  const providers = Array.isArray(cfg.providers) ? cfg.providers : [];
  const existing = findAnthropicProvider(providers);
  if (!existing || !String(existing.apiKey || '').trim()) {
    throw new Error('No Claude API Key configured yet.');
  }

  const discovered = await discoverAnthropicModels(httpJson, '');
  const { models, added } = mergeDiscoveredModels(existing.models, discovered);
  existing.models = models;

  const putRes = await httpJson('/api/v1/config?sync=1', 'PUT', cfg, 10000);
  if (!putRes.ok || putRes.data?.ok === false) {
    throw new Error(putRes.data?.error || `Failed to sync Claude models (HTTP ${putRes.status})`);
  }

  return {
    addedModels: added,
    totalModels: models.length,
    synced: Boolean(putRes.data?.synced),
  };
}

module.exports = {
  ANTHROPIC_PROVIDER_ID,
  ANTHROPIC_PROVIDER_NAME,
  ANTHROPIC_API,
  ANTHROPIC_BASE_URL,
  ANTHROPIC_AUTH,
  DEFAULT_CLAUDE_MODEL,
  isMaskedSecret,
  buildClaudeModelConfig,
  mergeDiscoveredModels,
  findAnthropicProvider,
  getClaudeProviderSummary,
  saveClaudeApiKey,
  refreshClaudeModels,
};
