const test = require('node:test');
const assert = require('node:assert/strict');
const { listGeminiChatModels } = require('./gemini_provider');

test('Gemini catalog filters non-chat models and follows pagination without leaking key in URL', async () => {
  const model = id => ({name: 'models/' + id, supportedGenerationMethods: ['generateContent']});
  const ids = await listGeminiChatModels('fake-secret', async (url, opts) => {
    assert.ok(!url.includes('fake-secret'));
    assert.equal(opts.headers['x-goog-api-key'], 'fake-secret');
    assert.equal(opts.redirect, 'error');
    return {ok:true, json:async () => new URL(url).searchParams.has('pageToken') ?
      {models:[model('gemini-flash'), model('gemini-pro')]} :
      {models:[model('gemini-flash'),model('gemini-image'),model('gemini-a,b'),{name:'models/gemini-other'}],nextPageToken:'abc'}};
  });
  assert.deepEqual(ids, ['gemini-flash','gemini-pro']);
});
test('Gemini rejects invalid key and empty catalog', async () => {
  await assert.rejects(listGeminiChatModels('fake', async () => ({ok:false,status:403})),/HTTP 403/);
  await assert.rejects(listGeminiChatModels('fake', async () => ({ok:true,json:async()=>({})})),/no Gemini/);
});
