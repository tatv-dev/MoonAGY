const test = require('node:test');
const assert = require('node:assert/strict');

const {
  ANTHROPIC_API,
  ANTHROPIC_AUTH,
  ANTHROPIC_BASE_URL,
  ANTHROPIC_PROVIDER_ID,
  getClaudeProviderSummary,
  saveClaudeApiKey,
  refreshClaudeModels,
} = require('./claude_provider');

function makeMockGateway(initialConfig, discoverHandler) {
  let config = JSON.parse(JSON.stringify(initialConfig));
  const calls = [];

  async function httpJson(urlPath, method = 'GET', bodyObj = null) {
    calls.push({ urlPath, method, bodyObj: bodyObj ? JSON.parse(JSON.stringify(bodyObj)) : null });
    if (urlPath === '/api/v1/config' && method === 'GET') {
      return { ok: true, status: 200, data: { config: JSON.parse(JSON.stringify(config)) } };
    }
    if (urlPath === '/api/v1/providers/models' && method === 'POST') {
      return discoverHandler(bodyObj);
    }
    if (urlPath === '/api/v1/config?sync=1' && method === 'PUT') {
      config = JSON.parse(JSON.stringify(bodyObj));
      return { ok: true, status: 200, data: { ok: true, synced: true } };
    }
    throw new Error(`Unexpected request: ${method} ${urlPath}`);
  }

  return { httpJson, calls, getConfig: () => config };
}

test('saveClaudeApiKey adds anthropic provider and preserves existing providers and settings', async () => {
  const initialConfig = {
    routing: { strategy: 'cost' },
    antigravity: { unlockOrchestrator: true },
    providers: [
      {
        id: 'openrouter',
        name: 'OpenRouter',
        api: 'openai-compatible',
        auth: 'bearer',
        apiKey: 'sk-or-••••9999',
        models: [{ id: 'openai/gpt-4.1', enabled: true }],
      },
    ],
  };

  const gw = makeMockGateway(initialConfig, (req) => {
    assert.equal(req.providerId, ANTHROPIC_PROVIDER_ID);
    assert.equal(req.baseUrl, ANTHROPIC_BASE_URL);
    assert.equal(req.api, ANTHROPIC_API);
    assert.equal(req.auth, ANTHROPIC_AUTH);
    assert.equal(req.apiKey, 'sk-ant-dummy-test-key-0001');
    return {
      ok: true,
      status: 200,
      data: {
        ok: true,
        models: [
          { id: 'claude-sonnet-4-5', name: 'Claude Sonnet 4.5' },
          { id: 'claude-haiku-4-5', name: 'Claude Haiku 4.5' },
        ],
      },
    };
  });

  const res = await saveClaudeApiKey('  sk-ant-dummy-test-key-0001  ', { httpJson: gw.httpJson });
  assert.equal(res.updated, false);
  assert.equal(res.addedModels, 2);
  assert.equal(res.totalModels, 2);
  assert.equal(res.synced, true);

  const saved = gw.getConfig();
  assert.deepEqual(saved.routing, { strategy: 'cost' });
  assert.deepEqual(saved.antigravity, { unlockOrchestrator: true });
  assert.equal(saved.providers.length, 2);
  assert.equal(saved.providers[0].apiKey, 'sk-or-••••9999');

  const anthropic = saved.providers[1];
  assert.equal(anthropic.id, 'anthropic');
  assert.equal(anthropic.api, 'anthropic-messages');
  assert.equal(anthropic.baseUrl, 'https://api.anthropic.com');
  assert.equal(anthropic.auth, 'apiKey');
  assert.equal(anthropic.apiKey, 'sk-ant-dummy-test-key-0001');
  assert.deepEqual(
    anthropic.models.map((m) => m.id),
    ['claude-sonnet-4-5', 'claude-haiku-4-5'],
  );
});

test('saveClaudeApiKey updates existing anthropic key and preserves existing model settings', async () => {
  const initialConfig = {
    providers: [
      {
        id: 'anthropic',
        name: 'Anthropic',
        enabled: true,
        api: 'anthropic-messages',
        baseUrl: 'https://api.anthropic.com',
        auth: 'apiKey',
        apiKey: 'sk-ant-••••0001',
        models: [
          { id: 'claude-sonnet-4-5', alias: 'custom-sonnet', enabled: false },
        ],
      },
    ],
  };

  const gw = makeMockGateway(initialConfig, () => ({
    ok: true,
    status: 200,
    data: {
      ok: true,
      models: [
        { id: 'claude-sonnet-4-5', name: 'Claude Sonnet 4.5' },
        { id: 'claude-opus-4-5', name: 'Claude Opus 4.5' },
      ],
    },
  }));

  const res = await saveClaudeApiKey('sk-ant-dummy-updated-key-0002', { httpJson: gw.httpJson });
  assert.equal(res.updated, true);
  assert.equal(res.addedModels, 1);
  assert.equal(res.totalModels, 2);

  const anthropic = gw.getConfig().providers[0];
  assert.equal(anthropic.apiKey, 'sk-ant-dummy-updated-key-0002');
  assert.equal(anthropic.models[0].id, 'claude-sonnet-4-5');
  assert.equal(anthropic.models[0].alias, 'custom-sonnet');
  assert.equal(anthropic.models[0].enabled, false);
  assert.equal(anthropic.models[1].id, 'claude-opus-4-5');
  assert.equal(anthropic.models[1].enabled, true);
});

test('saveClaudeApiKey rejects empty and masked placeholders without mutating config', async () => {
  const gw = makeMockGateway({ providers: [] }, () => {
    throw new Error('should not be called');
  });

  await assert.rejects(() => saveClaudeApiKey('   ', { httpJson: gw.httpJson }), /Please enter a Claude/);
  await assert.rejects(() => saveClaudeApiKey('sk-ant-••••1234', { httpJson: gw.httpJson }), /masked placeholder/);
  await assert.rejects(() => saveClaudeApiKey('[REDACTED]', { httpJson: gw.httpJson }), /masked placeholder/);
  assert.equal(gw.calls.length, 0);
});

test('saveClaudeApiKey aborts without saving when gateway verification fails', async () => {
  const initialConfig = {
    providers: [{ id: 'anthropic', apiKey: 'sk-ant-••••0001', models: [{ id: 'claude-sonnet-4-5', enabled: true }] }],
  };
  const gw = makeMockGateway(initialConfig, () => ({
    ok: true,
    status: 200,
    data: { ok: false, error: 'HTTP 401: invalid x-api-key' },
  }));

  await assert.rejects(
    () => saveClaudeApiKey('sk-ant-dummy-bad-key', { httpJson: gw.httpJson }),
    /HTTP 401: invalid x-api-key/,
  );
  assert.equal(gw.getConfig().providers[0].apiKey, 'sk-ant-••••0001');
  assert.equal(gw.calls.some((c) => c.method === 'PUT'), false);
});

test('refreshClaudeModels reuses saved gateway key and merges newly discovered models', async () => {
  const initialConfig = {
    providers: [
      {
        id: 'anthropic',
        apiKey: 'sk-ant-••••0001',
        models: [{ id: 'claude-sonnet-4-5', enabled: true }],
      },
    ],
  };
  const gw = makeMockGateway(initialConfig, (req) => {
    assert.equal(req.apiKey, '');
    return {
      ok: true,
      status: 200,
      data: {
        ok: true,
        models: [
          { id: 'claude-sonnet-4-5', name: 'Claude Sonnet 4.5' },
          { id: 'claude-opus-4-5', name: 'Claude Opus 4.5' },
        ],
      },
    };
  });

  const res = await refreshClaudeModels({ httpJson: gw.httpJson });
  assert.equal(res.addedModels, 1);
  assert.equal(res.totalModels, 2);
  assert.equal(gw.getConfig().providers[0].models.length, 2);
});

test('getClaudeProviderSummary returns masked state without exposing raw keys', () => {
  const empty = getClaudeProviderSummary([]);
  assert.deepEqual(empty, {
    configured: false,
    enabled: false,
    maskedApiKey: '',
    totalModels: 0,
    enabledModels: 0,
  });

  const populated = getClaudeProviderSummary([
    {
      id: 'anthropic',
      enabled: true,
      hasApiKey: true,
      maskedApiKey: 'sk-ant-••••0001',
      models: [
        { id: 'claude-sonnet-4-5', enabled: true },
        { id: 'claude-haiku-4-5', enabled: false },
      ],
    },
  ]);
  assert.deepEqual(populated, {
    configured: true,
    enabled: true,
    maskedApiKey: 'sk-ant-••••0001',
    totalModels: 2,
    enabledModels: 1,
  });
});
