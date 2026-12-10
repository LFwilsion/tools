import assert from 'node:assert/strict';
import test from 'node:test';
import * as core from '../core.mjs';
const { targetOrigin, codeDeadline, onDocument, toolsRequest, toolsTab, toolsDocument } = core;

const tools = 'http://localhost:8848';
const site = 'https://example.org';

test('binds to exact web origins and permits local QA pages', () => {
  for (const url of [site, `${site}:8443`, 'http://127.0.0.1:8848', 'http://localhost:8000', 'http://[::1]:9000']) {
    assert.equal(targetOrigin(`${url}/form?q=x`), url);
  }
  for (const url of [tools, 'http://example.org', 'http://localhost.example', 'about:blank', 'file:///form', 'chrome://settings', `blob:${site}/id`, 'https://user@example.org', '']) {
    assert.equal(targetOrigin(url), null);
  }
});

test('bounds the lifetime from request start, allowing for whole-second rounding', () => {
  assert.equal(codeDeadline({ expiresAt: 130, serverTime: 100 }, 2000), 30500);
  for (const times of [[100,100], [99,100], ['130',100], [Infinity,100]]) {
    assert.throws(() => codeDeadline({expiresAt: times[0], serverTime: times[1]}, 0));
  }
});

test('strips both kinds of query and ordinary anchors without confusing hash and parent paths', () => {
  assert.equal(core.targetPage(`${site}/shell?secret=no#/child/login?token=no`), `${site}/shell#/child/login`);
  assert.equal(core.targetPage(`${site}/shell#access_token=private`), `${site}/shell`);
  for (const path of ['/#/child%2Fextra', '/bad%zz', '/#/a/%2e%2e/b', '/#/a/%FF', '/#/a%3Ftoken=private']) {
    assert.equal(core.targetPage(site + path), null);
  }
});

test('pins injections to documentId and verifies the returned frame and document', async () => {
  const ref = {tabId: 9, documentId: 'doc', frameId: 2};
  const invoke = async result => {
    globalThis.chrome = { scripting: { executeScript: async options => {
      assert.deepEqual(options.target, {tabId: 9, documentIds: ['doc']});
      assert.equal(options.world, 'ISOLATED');
      return [result];
    } } };
    return onDocument(ref, () => {}, []);
  };
  assert.equal(await invoke({...ref, result: 'ok'}), 'ok');
  await assert.rejects(invoke({...ref, frameId: 0, result: 'ok'}));
  await assert.rejects(invoke({...ref, documentId: 'replacement', result: 'ok'}));
});

test('Tools bridge pins the request URL, rejects redirects and maps login expiry', async () => {
  globalThis.window = globalThis;
  globalThis.top = globalThis;
  globalThis.location = new URL(`${tools}/`);
  globalThis.origin = tools;
  let calls = 0;
  globalThis.fetch = async (url, options) => {
    calls++;
    assert.equal(url.origin, tools);
    assert.equal(options.redirect, 'error');
    assert.equal(options.credentials, 'same-origin');
    assert.equal(options.mode, 'same-origin');
    assert.equal(options.method, 'POST');
    assert.equal(url.search, '');
    const page = `${site}/#/login`;
    if (url.pathname.endsWith('/code')) {
      assert.equal(url.pathname, '/api/autofill/code');
      assert.equal(options.headers['Content-Type'], 'application/json');
      assert.deepEqual(JSON.parse(options.body), {id: 7, page});
      return {status: 401};
    }
    assert.equal(url.pathname, '/api/autofill/matches');
    assert.deepEqual(JSON.parse(options.body), {page});
    return {ok: true, status: 200, json: async () => ({accounts: []})};
  };
  const page = `${site}/#/login`;
  assert.deepEqual(await toolsRequest('accounts', page, null), {data: {accounts: []}});
  assert.deepEqual(await toolsRequest('code', page, 7), {error: 'login'});
  assert.deepEqual(await toolsRequest('accounts', `${page}?token=private`, null), {error: 'tools'});
  globalThis.location = new URL('http://localhost:8849/');
  assert.deepEqual(await toolsRequest('code', site, 7), {error: 'tools'});
  assert.equal(calls, 2);
});

test('selects an exact-origin Tools tab in the same browser context or creates an inactive one', async () => {
  const context = {incognito: false, windowId: 3};
  const local = {...context, id: 9, url: `${tools}/`};
  const tabs = [{...local, url: 'http://localhost:8849/'}, {...local, incognito: true}, {...local, pendingUrl: site}];
  globalThis.chrome = {tabs: {
    query: async filter => { assert.deepEqual(filter, {url: 'http://localhost/*'}); return tabs; },
    create: async options => { assert.deepEqual(options, {url: `${tools}/`, active: false, windowId: 3}); return {id: 12}; },
    get: async () => ({...local, pendingUrl: site})
  }};
  assert.deepEqual(await toolsTab(context), {id: 12});
  tabs.push(local);
  assert.equal(await toolsTab(context), local);
  await assert.rejects(toolsDocument(9), /tools/);
});
