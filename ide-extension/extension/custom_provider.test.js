const test = require('node:test');
const assert = require('node:assert/strict');
const {parseCurl, draft, probe, fly} = require('./custom_provider');
const sample = `curl -X POST '${fly.baseUrl}/chat/completions' \\
 -H 'Content-Type: application/json' -H 'Authorization: Bearer dummy-test' \\
 --data-raw '{"model":"${fly.model}","messages":[{"content":"not forwarded"}]}'`;
test('multiline curl extracts only connection fields', () => {
  assert.deepEqual(parseCurl(sample), {...fly, apiKey:'dummy-test'});
  assert.deepEqual(parseCurl(sample.replaceAll('\n','\r\n')), parseCurl(sample));
});
test('Responses and Messages infer format and normalize endpoints', () => {
  for (const [suffix,api] of [['responses','openai-responses'],['messages','anthropic-messages']]) {
    const f = parseCurl(`curl https://api.example.org/v1/${suffix}/ -H 'x-api-key: dummy' -d '{"model":"a"}'`);
    assert.equal(f.api,api); assert.equal(f.baseUrl,'https://api.example.org/v1'); assert.equal(f.apiKey,'dummy');
  }
});
test('rejects shell operators, file bodies and unsafe destinations', () => {
  for (const s of [sample+'; echo bad',sample+' | sh','curl https://example.org/responses -d @file',sample.replace('https:', 'http:'),sample.replace('api.flyrouter.ai','user@api.flyrouter.ai'), sample.replace('completions','completions?token=test')]) assert.throws(()=>parseCurl(s));
});
test('explicit CLI args keep secrets out of argv and deduplicate models', () => {
  const f = {...parseCurl(sample),model:'a, b,a',action:'save'};
  const {args,payload} = draft(f);
  assert.equal(args.includes('dummy-test'),false); assert.ok(args.includes('a,b')); assert.equal(payload.modelId,'a');
  assert.throws(()=>draft({...f,alias:'one'}));
  assert.ok(draft({...f,preset:'flyrouter',model:'',alias:'one'}).args.includes(fly.model));
});
test('gateway draft actions use expected routes and suppress upstream secrets', async () => {
  const {payload} = draft(parseCurl(sample));
  for (const action of ['models','test','test-tools']) {
    const ids = await probe(action,payload,async (url,method,data)=>{
      assert.equal(url,'/api/v1/providers/'+action); assert.equal(method,'POST'); assert.equal(data.apiKey,'dummy-test');
      return {ok:true,data:{ok:true,models:[{id:'a'},{id:'a'},{id:'b'}]}};
    });
    assert.deepEqual(ids,action==='models'?['a','b']:[]);
  }
  await assert.rejects(probe('test',payload,async()=>({ok:true,data:{ok:false,error:'dummy-test'}})),e=>!e.message.includes('dummy-test'));
});
