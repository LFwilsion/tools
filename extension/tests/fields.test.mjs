import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import {mkdtemp, rm} from 'node:fs/promises';
import http from 'node:http';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import test from 'node:test';
import {promisify} from 'node:util';
import {targetField} from '../fields.mjs';

// Runs inside an ordinary loopback test page using synthetic inputs only.
function exercise(field) {
  const root = document.querySelector('main');
  const context = {origin: location.origin, href: location.href, topHref: location.href, token: 'test'};
  const delivery = {code: '012345', wallDeadline: Date.now() + 30000, monotonicDeadline: performance.timeOrigin + performance.now() + 30000};
  const call = (action, payload = null) => field(action, context, payload);
  const equal = (actual, expected, label) => { if (actual !== expected) throw new Error(label); };
  const markup = (html, focus = false) => {
    root.innerHTML = html;
    if (focus) root.querySelector('input').focus();
    return root.querySelector('input');
  };
  const slots = '<span><input maxlength="1" inputmode="numeric"></span>'.repeat(6);
  try {
    for (const type of ['text','tel','number']) {
      const el = markup(`<form><input type="${type}"></form>`, true);
      const events = [];
      for (const name of ['input','change','submit','keydown']) root.addEventListener(name, () => events.push(name), {once: true});
      equal(call('capture'), 'ready', `focused ${type}`);
      equal(call('fill', delivery), 'filled', `fill ${type}`);
      equal(el.value, delivery.code, `leading zero ${type}`);
      equal(events.join(','), 'input,change', 'only input and change events');
    }
    for (const html of ['<input autocomplete="one-time-code">','<label>验证码<input></label>','<input name="verificationCode">','<input id="otp">']) {
      markup(html);
      equal(call('capture'), 'ready', `recognized ${html}`);
    }
    for (const html of ['<input type="password">','<input autocomplete="username">','<input name="login">','<input name="identifier">','<input name="email">','<input readonly id="otp">','<fieldset disabled><input id="otp"></fieldset>','<div hidden><input id="otp"></div>','<div style="opacity:0"><input id="otp"></div>','<input aria-hidden="true" id="otp">','<input maxlength="1">']) {
      markup(html, true);
      equal(call('capture'), 'field', `ineligible ${html}`);
    }
    markup('<input id="otp"><input autocomplete="one-time-code">');
    equal(call('capture'), 'field', 'ambiguous pair');
    markup('<input type="password"><input id="otp">', true);
    equal(call('capture'), 'field', 'focus on password');
    markup('<form><input><input type="password"></form>', true);
    equal(call('capture'), 'field', 'unlabelled username in login form');
    markup('<input id="otp" style="position:fixed;left:-9999px">');
    equal(call('capture'), 'field', 'offscreen field');
    markup(`<div>${slots}</div>`);
    equal(call('capture'), 'ready', 'nested numeric slots');
    equal(call('fill', delivery), 'filled', 'fill numeric slots');
    equal(Array.from(root.querySelectorAll('input'), el => el.value).join(''), delivery.code, 'slot order');
    markup(`<div>${slots}</div><div>${slots}</div>`);
    equal(call('capture'), 'field', 'ambiguous groups');
    markup(`<section>${slots}</section>`);
    equal(call('capture'), 'ready', 'capture group before length check');
    equal(call('check', {digits: 8}), 'field', 'length mismatch before code delivery');
    equal(call('fill', {...delivery, code:'01234567'}), 'field', 'slot length mismatch');
    equal(root.querySelector('input').value, '', 'length mismatch before writes');
    let el = markup('<input id="otp">');
    equal(call('capture'), 'ready', 'capture before replacement');
    el.replaceWith(el.cloneNode());
    equal(call('check'), 'changed', 'replaced field');
    el = markup('<input id="otp">');
    equal(call('capture'), 'ready', 'capture before expiry');
    equal(call('fill', {...delivery, wallDeadline: Date.now()}), 'expired', 'expiry at injection');
    equal(el.value, '', 'expired value never written');
    equal(call('capture'), 'ready', 'capture before navigation');
    history.replaceState(null, '', '?changed');
    equal(call('check'), 'changed', 'same-document navigation');
    equal(field('capture', {...context, origin: 'https://example.org'}), 'changed', 'origin mismatch');
    document.documentElement.dataset.test = 'passed';
  } catch (error) { document.documentElement.dataset.test = error.message; }
}

test('Chrome DOM selection, identity, segmented delivery and safety checks', async t => {
  const html = `<!doctype html><html><body><main></main><script>(${exercise})(${targetField});</script></body></html>`;
  const server = http.createServer((req, res) => res.writeHead(200, {'Content-Type':'text/html; charset=utf-8'}).end(html));
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  const profile = await mkdtemp(join(tmpdir(), 'tools-otp-test-'));
  t.after(() => rm(profile, {recursive: true, force: true, maxRetries: 3}));
  const chrome = process.env.CHROME_BIN || (process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');
  const {stdout} = await promisify(execFile)(chrome, ['--headless', '--disable-extensions', '--disable-background-networking', '--no-first-run', `--user-data-dir=${profile}`, '--dump-dom', `http://127.0.0.1:${server.address().port}/`], {timeout: 20000, maxBuffer: 1024 * 1024});
  assert.equal(stdout.match(/<html data-test="([^"]*)"/u)?.[1], 'passed');
});
