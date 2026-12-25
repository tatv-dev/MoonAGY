'use strict';

const fly = { name: 'FlyRouter', api: 'openai-compatible', baseUrl: 'https://api.flyrouter.ai/v1', model: 'deepseek-v4.1-flash-1214-free' };
const formats = new Map([['/chat/completions', 'openai-compatible'], ['/responses', 'openai-responses'], ['/messages', 'anthropic-messages']]);

function endpoint(raw, format) {
  let u;
  try { u = new URL(raw); } catch { throw Error('Enter a valid provider URL.'); }
  const local = ['localhost', '127.0.0.1', '[::1]'].includes(u.hostname);
  if ((u.protocol !== 'https:' && !(local && u.protocol === 'http:')) || u.username || u.password || u.search || u.hash) {
    throw Error('Use HTTPS (HTTP only on loopback), without credentials, query or fragment.');
  }
  let path = u.pathname.replace(/\/+$/, '');
  const suffix = [...formats.keys()].find(s => path.endsWith(s));
  const api = formats.get(suffix) || format;
  if (![...formats.values()].includes(api) || (format && format !== api)) throw Error('Check the API format and endpoint.');
  if (suffix) path = path.slice(0, -suffix.length);
  return { api, baseUrl: u.origin + path };
}

// Parse a small literal subset only. Never expand variables, read files or invoke a shell.
function words(text) {
  if (!text || text.length > 65536) throw Error('Paste a cURL example up to 64 KB.');
  const out = [];
  let word = '', quote = '';
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (c === '\\' && quote !== "'") {
      if (text[i+1] === '\r') i++;
      if (text[++i] === '\n') continue;
      if (i >= text.length) throw Error('Incomplete cURL escape.');
      word += text[i];
    } else if (quote) {
      if (c === quote) quote = ''; else word += c;
    } else if (c === '"' || c === "'") quote = c;
    else if (/\s/.test(c)) { if (word) out.push(word); word = ''; }
    else if (/[;|&<>`$]/.test(c)) throw Error('Only literal cURL arguments are supported.');
    else word += c;
  }
  if (quote) throw Error('Unclosed cURL quote.');
  if (word) out.push(word);
  return out;
}

function parseCurl(text) {
  const args = words(text);
  if (!/^curl(?:\.exe)?$/i.test(args[0])) throw Error('Expected a curl command.');
  let url, body, apiKey = '';
  for (let i = 1; i < args.length; i++) {
    const arg = args[i];
    if (['-X','--request'].includes(arg) && /^post$/i.test(args[++i])) continue;
    if (['-H','--header'].includes(arg)) {
      const header = args[++i] || '';
      const match = /^(?:authorization:\s*bearer\s+|x-api-key:\s*)([^\s$`]+)$/i.exec(header.trim());
      if (match) apiKey = match[1];
      continue;
    }
    if (['-d','--data','--data-raw','--data-binary','--json'].includes(arg) && !body) {
      try { body = JSON.parse(args[++i]); } catch { throw Error('Expected literal JSON request body.'); }
      continue;
    }
    if (!url && (arg === '--url' || /^https?:\/\//i.test(arg))) { url = arg === '--url' ? args[++i] : arg; continue; }
    throw Error('Unsupported cURL option or multiple requests.');
  }
  const target = endpoint(url);
  const name = target.baseUrl === fly.baseUrl ? fly.name : new URL(url).hostname.replace(/^api\./, '');
  return { ...target, name, apiKey, model: typeof body?.model === 'string' ? body.model : '' };
}

function draft(msg) {
  const isFly = msg.preset === 'flyrouter';
  const src = isFly ? fly : msg;
  const {api, baseUrl} = endpoint(src.baseUrl, src.api);
  const name = src.name.trim();
  const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  if (!slug || slug.length > 60) throw Error('Enter a short provider name with letters or digits.');
  const apiKey = msg.apiKey.trim();
  if (!apiKey || /\s/.test(apiKey)) throw Error('Enter an API key.');
  const models = [...new Set((msg.model.trim() || (isFly ? fly.model : '')).split(',').map(s => s.trim()).filter(Boolean))];
  if (!models.length && msg.action !== 'models') throw Error('Enter a Model ID or fetch models.');
  const alias = msg.alias?.trim();
  if (alias && models.length !== 1 && msg.action === 'save') throw Error('An alias requires exactly one model.');
  const auth = api === 'anthropic-messages' ? 'apiKey' : 'bearer';
  const id = isFly ? 'flyrouter' : 'custom-' + slug;
  const args = ['add-provider','--id',id,'--name',name,'--api',api,'--base-url',baseUrl,'--auth',auth,'--model',models.join(','),
    ...(alias ? ['--alias',alias] : []),'--api-key-env','MOONAGY_TMP_KEY','--sync','--json'];
  return {args, payload: {api, baseUrl, auth, apiKey, modelId: models[0]}};
}

async function probe(action, payload, httpJson) {
  if (!['models','test','test-tools'].includes(action)) throw Error('Invalid provider action.');
  const {ok,data,status} = await httpJson('/api/v1/providers/' + action, 'POST', payload, 40000);
  if (!ok || !data?.ok) {
    const code = String(data?.error || '').match(/\b[45]\d\d\b/)?.[0] || (!ok ? status : '');
    throw Error('Provider check failed' + (code ? ' (HTTP ' + code + ')' : '') + (action === 'models' ? '. Enter model IDs manually.' : '. Check URL, key and model support.'));
  }
  if (action !== 'models') return [];
  const ids = [...new Set((data.models || []).map(m => m.id).filter(id => typeof id === 'string' && id && !/[,\r\n]/.test(id)))];
  if (!ids.length) throw Error('No models returned. Enter model IDs manually.');
  return ids;
}
module.exports = {parseCurl, draft, probe, fly};
