import {codeDeadline, frameLocation, inject, mainDocument, onDocument, targetOrigin, targetPage, toolsDocument, toolsRequest, toolsTab} from './core.mjs';
import {targetField} from './fields.mjs';

export async function prepare(tab) {
  const origin = targetOrigin(tab.url);
  const matchPage = targetPage(tab.url);
  if (!origin || !matchPage || tab.pendingUrl) return;
  const page = await mainDocument(tab.id, tab.url);
  const context = {origin, href: page.href, topHref: page.href, token: crypto.randomUUID()};
  let frame = page;
  const locationState = await onDocument(page, targetField, ['locate', context]);
  if (locationState === 'nested') {
    const rows = await inject({tabId: tab.id, allFrames: true}, targetField, ['locate', context]);
    const matches = rows.filter(row => row.frameId !== 0 && row.documentId && row.result === 'here');
    if (matches.length !== 1) return;
    const {frameId, documentId} = matches[0];
    frame = {tabId: tab.id, frameId, documentId};
    const child = await onDocument(frame, frameLocation);
    if (child.top || child.origin !== context.origin || targetOrigin(child.href) !== context.origin) return;
    context.href = child.href;
  } else if (locationState !== 'here') throw new Error('changed');
  if (await onDocument(frame, targetField, ['capture', context]) !== 'ready') return;
  await checkPage(page);
  const candidate = await toolsTab(tab);
  const bridge = await toolsDocument(candidate.id);
  const result = await onDocument(bridge, toolsRequest, ['accounts', matchPage, null]);
  if (!result?.data?.accounts.length) return;
  await checkPage(page);
  return {page, frame, bridge, context, accounts: result.data.accounts};
}

async function checkPage(page) {
  const current = await chrome.tabs.get(page.tabId);
  if (!current.active || current.url !== page.href || current.pendingUrl || (await onDocument(page, frameLocation)).href !== page.href) throw new Error('changed');
}

async function currentCode(bridge, matchPage, id) {
  const start = Date.now();
  const steadyStart = performance.timeOrigin + performance.now();
  const response = await onDocument(bridge, toolsRequest, ['code', matchPage, id]);
  if (!response?.data) throw new Error('unavailable');
  const data = response.data;
  return {data, wallDeadline: codeDeadline(data, start), monotonicDeadline: codeDeadline(data, steadyStart)};
}

export async function fill({page, frame, context, bridge, accounts}, id) {
  if (!accounts.some(account => account.id === id)) return;
  const matchPage = targetPage(page.href);
  if (!matchPage) return;
  await checkPage(page);
  const readiness = await onDocument(frame, targetField, ['check', context]);
  if (readiness !== 'ready') throw new Error(readiness);
  let {data, wallDeadline, monotonicDeadline} = await currentCode(bridge, matchPage, id);
  if (Date.now() >= wallDeadline || performance.timeOrigin + performance.now() >= monotonicDeadline) {
    await new Promise(resolve => setTimeout(resolve, 1600));
    await checkPage(page);
    if (await onDocument(frame, targetField, ['check', context]) !== 'ready') throw new Error('changed');
    ({data, wallDeadline, monotonicDeadline} = await currentCode(bridge, matchPage, id));
  }
  await checkPage(page);
  // Recheck without the code after the network round trip. The injection itself also checks.
  const stillReady = await onDocument(frame, targetField, ['check', context, {digits: data.code.length}]);
  if (stillReady !== 'ready') throw new Error(stillReady);
  if (Date.now() >= wallDeadline || performance.timeOrigin + performance.now() >= monotonicDeadline) throw new Error('expired');
  const result = await onDocument(frame, targetField, ['fill', context, {code: data.code, wallDeadline, monotonicDeadline}]);
  if (result !== 'filled') throw new Error(result);
}
