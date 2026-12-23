'use strict';

// Use Google's catalog instead of pinning a model that may be retired.
async function listGeminiChatModels(key, request = globalThis.fetch) {
  const url = new URL('https://generativelanguage.googleapis.com/v1beta/models');
  url.searchParams.set('pageSize', '1000');
  const models = new Set();
  const seen = new Set();
  for (;;) {
    const response = await request(url.href, {
      headers: { 'x-goog-api-key': key }, redirect: 'error', signal: AbortSignal.timeout(15000),
    });
    if (!response.ok) throw new Error(`Gemini catalog HTTP ${response.status}. Check your AI Studio key and API access.`);
    const page = await response.json();
    for (const model of page.models || []) {
      const id = String(model.name || '').replace(/^models\//, '');
      if (!/^gemini-[a-z0-9.-]+$/i.test(id) || /image|audio|tts|robotics|embedding|live|computer-use/i.test(id)) continue;
      if (model.supportedGenerationMethods?.includes('generateContent')) models.add(id);
    }
    if (!page.nextPageToken) break;
    if (seen.has(page.nextPageToken) || seen.size >= 10) throw new Error('Invalid Gemini catalog pagination');
    seen.add(page.nextPageToken);
    url.searchParams.set('pageToken', page.nextPageToken);
  }
  if (!models.size) throw new Error('Google returned no Gemini chat models for this key.');
  return [...models].sort();
}

module.exports = { listGeminiChatModels };
