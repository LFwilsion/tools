export const TOOLS = 'http://localhost:8848';

export function targetOrigin(raw) {
  try {
    const url = new URL(raw);
    if (url.username || url.password || url.origin === TOOLS) return null;
    const loopback = ['localhost', '[::1]'].includes(url.hostname) || /^127(?:\.\d{1,3}){3}$/.test(url.hostname);
    if (url.protocol === 'https:' || (url.protocol === 'http:' && loopback)) return url.origin;
  } catch { /* Chrome also exposes non-web tabs without a URL. */ }
  return null;
}

export function targetPage(raw) {
  const origin = targetOrigin(raw);
  if (!origin || !/^https?:\/\/[^/?#]+/i.test(raw) || /[\\\t\r\n]/.test(raw)) return null;
  try {
    const url = new URL(raw);
    const route = url.hash.startsWith('#/') ? url.hash.slice(1).split('?')[0] : '';
    for (const path of [url.pathname, route]) {
      if (path.includes('//')) return null;
      for (const segment of path.split('/')) {
        const value = decodeURIComponent(segment);
        if (/[/\\?#%\p{Cc}]/u.test(value) || value === '.' || value === '..') return null;
      }
    }
    const page = origin + url.pathname + (route ? `#${route}` : '');
    return page.length <= 2048 ? page : null;
  } catch { return null; }
}

export function codeDeadline({expiresAt, serverTime}, requestStart) {
  if (!Number.isSafeInteger(expiresAt) || !Number.isSafeInteger(serverTime) || expiresAt <= serverTime) throw new Error('expired');
  // Server timestamps are whole seconds. Reserve an additional half second for delivery.
  return requestStart + (expiresAt - serverTime) * 1000 - 1500;
}

export async function inject(target, func, args = []) {
  return chrome.scripting.executeScript({target, world: 'ISOLATED', func, args});
}

export async function onDocument(ref, func, args = []) {
  const results = await inject({tabId: ref.tabId, documentIds: [ref.documentId]}, func, args);
  const row = results[0];
  if (results.length !== 1 || row.documentId !== ref.documentId || row.frameId !== ref.frameId) throw new Error('changed');
  return row.result;
}

// Injected functions are serialized by Chrome and must be self-contained.
export function frameLocation() {
  return {href: location.href, origin: window.origin, top: window === window.top};
}

export async function mainDocument(tabId, href) {
  const [row] = await inject({tabId, frameIds: [0]}, frameLocation);
  if (!row?.documentId || row.frameId !== 0 || !row.result?.top || row.result.href !== href || row.result.origin !== new URL(href).origin) throw new Error('changed');
  return {tabId, frameId: 0, documentId: row.documentId, href};
}

export async function toolsRequest(operation, page, id) {
  const trusted = 'http://localhost:8848';
  const here = new URL(location.href);
  if (window !== window.top || here.origin !== trusted || window.origin !== trusted || here.username || here.password) return {error: 'tools'};
  const codeRequest = operation === 'code';
  if ((!codeRequest && operation !== 'accounts') || typeof page !== 'string' || page.includes('?')) return {error: 'tools'};
  const url = new URL(codeRequest ? '/api/autofill/code' : '/api/autofill/matches', trusted);
  if (url.origin !== trusted) return {error: 'tools'};
  const options = {method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(5000),
    headers: {'Content-Type': 'application/json'}, body: JSON.stringify(codeRequest ? {id, page} : {page})};
  try {
    const response = await fetch(url, options);
    if (response.status === 401) return {error: 'login'};
    if (!response.ok) return {error: 'tools'};
    const data = await response.json();
    if (codeRequest) {
      const {code, expiresAt, serverTime} = data;
      if (typeof code !== 'string' || !/^\d{6,8}$/.test(code)) return {error: 'tools'};
      return {data: {code, expiresAt, serverTime}};
    }
    const accounts = data.accounts.map(({id, issuer, account}) => {
      if (!Number.isSafeInteger(id) || id <= 0 || typeof issuer !== 'string' || typeof account !== 'string') throw new Error();
      return {id, issuer, account};
    });
    return {data: {accounts}};
  } catch { return {error: 'tools'}; }
}

function atTools(raw) {
  try {
    const url = new URL(raw);
    return url.origin === TOOLS && !url.username && !url.password;
  } catch { return false; }
}

export async function toolsTab(context) {
  const tabs = await chrome.tabs.query({url: 'http://localhost/*'});
  const matches = tabs.filter(t => t.incognito === context.incognito && atTools(t.url) && !t.pendingUrl);
  return matches.find(t => t.windowId === context.windowId) || matches[0] ||
    chrome.tabs.create({url: `${TOOLS}/`, active: false, windowId: context.windowId});
}

export async function toolsDocument(tabId) {
  const end = performance.now() + 5000;
  do {
    const tab = await chrome.tabs.get(tabId);
    if ((tab.pendingUrl && !atTools(tab.pendingUrl)) || (tab.url && tab.url !== 'about:blank' && !atTools(tab.url))) throw new Error('tools');
    if (!tab.pendingUrl && atTools(tab.url) && tab.status === 'complete') return mainDocument(tabId, tab.url);
    await new Promise(resolve => setTimeout(resolve, 80));
  } while (performance.now() < end);
  throw new Error('tools');
}
