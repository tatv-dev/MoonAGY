const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {
  SEARCH_AI_PROVIDER_ID,
  DEFAULT_SEARCH_AI_SETTINGS,
  normalizeSearchAiSettings,
  getSearchAiSummary,
  upsertSearchAiProvider,
  removeSearchAiProvider,
  checkChromeRemoteDebugging,
} = require('./search_ai_provider');

test('normalizeSearchAiSettings accepts loopback URLs and rejects remote or non-HTTP URLs', () => {
  assert.deepEqual(normalizeSearchAiSettings({}), DEFAULT_SEARCH_AI_SETTINGS);
  assert.deepEqual(
    normalizeSearchAiSettings({ cdpUrl: 'http://localhost:9222/', backgroundTab: false, emulateTools: false }),
    { cdpUrl: 'http://localhost:9222', backgroundTab: false, emulateTools: false },
  );
  assert.throws(() => normalizeSearchAiSettings({ cdpUrl: 'https://127.0.0.1:9222' }), /http:\/\//);
  assert.throws(() => normalizeSearchAiSettings({ cdpUrl: 'http://example.com:9222' }), /loopback/);
  assert.throws(() => normalizeSearchAiSettings({ cdpUrl: 'http://127.0.0.1' }), /port/);
});

test('upsertSearchAiProvider adds model with emulatedTools and preserves other providers', async () => {
  let savedConfig = {
    providers: [{ id: 'anthropic', name: 'Anthropic', enabled: true, models: [{ id: 'claude-sonnet-4-5', enabled: true }] }],
  };
  let synced = 0;

  const httpJson = async (urlPath, method, body) => {
    if (urlPath === '/api/v1/config' && method === 'GET') {
      return { ok: true, status: 200, data: savedConfig };
    }
    if (urlPath === '/api/v1/config' && method === 'PUT') {
      savedConfig = body;
      return { ok: true, status: 200, data: savedConfig };
    }
    if (urlPath === '/api/v1/antigravity/sync' && method === 'POST') {
      synced += 1;
      return { ok: true, status: 200, data: { ok: true } };
    }
    throw new Error(`Unexpected call: ${method} ${urlPath}`);
  };

  await upsertSearchAiProvider({
    settings: { cdpUrl: 'http://127.0.0.1:9222', backgroundTab: true, emulateTools: true },
    httpJson,
    ensureGatewayOnline: async () => {},
  });

  assert.equal(synced, 1);
  assert.equal(savedConfig.providers.length, 2);
  assert.equal(savedConfig.providers[0].id, 'anthropic');
  const added = savedConfig.providers[1];
  assert.equal(added.id, SEARCH_AI_PROVIDER_ID);
  assert.deepEqual(added.models[0].emulatedTools, ['read_file', 'list_directory']);

  const summary = getSearchAiSummary(savedConfig.providers);
  assert.equal(summary.added, true);
  assert.equal(summary.enabled, true);
});

test('removeSearchAiProvider removes only google-search-ai and syncs', async () => {
  let savedConfig = {
    providers: [
      { id: 'anthropic', name: 'Anthropic', enabled: true, models: [] },
      { id: SEARCH_AI_PROVIDER_ID, name: 'Google Search AI Mode', enabled: true, models: [{ id: 'google-search-ai-mode', enabled: true }] },
    ],
  };
  let synced = 0;

  const httpJson = async (urlPath, method, body) => {
    if (urlPath === '/api/v1/config' && method === 'GET') return { ok: true, status: 200, data: savedConfig };
    if (urlPath === '/api/v1/config' && method === 'PUT') { savedConfig = body; return { ok: true, status: 200, data: savedConfig }; }
    if (urlPath === '/api/v1/antigravity/sync' && method === 'POST') { synced += 1; return { ok: true, status: 200, data: { ok: true } }; }
    throw new Error(`Unexpected call: ${method} ${urlPath}`);
  };

  await removeSearchAiProvider({ httpJson, ensureGatewayOnline: async () => {} });
  assert.equal(synced, 1);
  assert.equal(savedConfig.providers.length, 1);
  assert.equal(savedConfig.providers[0].id, 'anthropic');
});

test('checkChromeRemoteDebugging parses /json/version and handles connection failure', async () => {
  const okRes = await checkChromeRemoteDebugging('http://127.0.0.1:9222', async (url, opts) => {
    assert.equal(url, 'http://127.0.0.1:9222/json/version');
    assert.equal(opts.redirect, 'error');
    return {
      ok: true,
      json: async () => ({ Browser: 'Chrome/140.0.0.0', 'Protocol-Version': '1.3' }),
    };
  });
  assert.deepEqual(okRes, { ok: true, browser: 'Chrome/140.0.0.0', protocolVersion: '1.3' });

  const errRes = await checkChromeRemoteDebugging('http://127.0.0.1:9222', async () => {
    throw new Error('ECONNREFUSED');
  });
  assert.equal(errRes.ok, false);
  assert.match(errRes.error, /ECONNREFUSED/);
});

test('rendered webview HTML script compiles with zero syntax errors and valid element IDs', () => {
  const src = fs.readFileSync(path.join(__dirname, 'extension.js'), 'utf8');
  const start = src.indexOf('function getHtml()');
  const end = src.indexOf('\nfunction activate(');
  assert.ok(start >= 0 && end > start, 'getHtml() block not found');
  const getHtml = new Function('crypto', src.slice(start, end) + '; return getHtml();');
  const html = getHtml({ randomBytes: () => Buffer.alloc(16) });
  const match = html.match(/<script[^>]*>([\s\S]*?)<\/script>/);
  assert.ok(match, 'rendered <script> not found');
  assert.doesNotThrow(() => new Function(match[1]));
  const body = html.slice(html.indexOf('<body>'), html.indexOf('<script'));
  const ids = [...new Set([...match[1].matchAll(/getElementById\('([^']+)'\)/g)].map((m) => m[1]))];
  const missing = ids.filter((id) => !body.includes(`id="${id}"`) && id !== 'btnRelaunchIde');
  assert.deepEqual(missing, []);
});

test('checkChromeRemoteDebugging accepts HTTP 404 when DevToolsActivePort matches port', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'moonagy-cdp-'));
  const activeFile = path.join(dir, 'DevToolsActivePort');
  try {
    fs.writeFileSync(activeFile, '9222\n/devtools/browser/14343cd1-test\n', 'utf8');
    const okRes = await checkChromeRemoteDebugging(
      'http://127.0.0.1:9222',
      async () => ({ ok: false, status: 404 }),
      { activePortPath: activeFile },
    );
    assert.deepEqual(okRes, {
      ok: true,
      browser: 'Chrome (DevTools for Agents)',
      protocolVersion: 'WebSocket',
      wsPath: '/devtools/browser/14343cd1-test',
    });

    const mismatchRes = await checkChromeRemoteDebugging(
      'http://127.0.0.1:9333',
      async () => ({ ok: false, status: 404 }),
      { activePortPath: activeFile },
    );
    assert.equal(mismatchRes.ok, false);
    assert.match(mismatchRes.error, /DevToolsActivePort/);

    const missingRes = await checkChromeRemoteDebugging(
      'http://127.0.0.1:9222',
      async () => ({ ok: false, status: 404 }),
      { activePortPath: path.join(dir, 'missing-file') },
    );
    assert.equal(missingRes.ok, false);
    assert.match(missingRes.error, /DevToolsActivePort/);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
