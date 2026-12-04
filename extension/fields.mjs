// Chrome runs this function in the isolated world of the chosen document.
export function targetField(action, context, delivery = null) {
  const {origin, topHref, token} = context;
  const changed = 'changed';
  function focused(root) {
    let el = root.activeElement;
    while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
    return el;
  }
  function currentFrame() {
    try {
      if (window.origin !== origin || location.origin !== origin || top.location.href !== topHref || document.visibilityState !== 'visible') return false;
      let frame = window;
      while (frame !== top) {
        if (frame.parent.origin !== origin || focused(frame.parent.document)?.contentWindow !== frame) return false;
        frame = frame.parent;
      }
      return true;
    } catch { return false; }
  }
  if (!currentFrame()) return changed;
  const active = focused(document);
  if (active?.matches('iframe, frame')) return 'nested';
  if (action === 'locate') return 'here';
  if (context.href !== location.href) return changed;

  function hints(el) {
    const labelledBy = (el.getAttribute('aria-labelledby') || '').split(/\s+/).map(id => el.getRootNode().getElementById(id)?.textContent || '');
    return [el.id, el.name, el.placeholder, el.getAttribute('aria-label'), ...labelledBy, ...Array.from(el.labels || [], label => label.textContent)].join(' ');
  }
  const otp = /one[\s_-]*time|\botp|\btotp|\b(?:2fa|mfa)\b|authenticator|(?:verification|security|authenticate|authentication|login|sms|verify)[\s_-]*(?:code|token)|验证码|校验码|动态码|動態碼|驗證碼/i;
  function recognized(el) {
    return el.autocomplete.toLowerCase().split(/\s+/).includes('one-time-code') || otp.test(hints(el));
  }
  function eligible(el) {
    if (!['text','tel','number'].includes(el.type) || el.readOnly || el.matches(':disabled') || el.closest('[inert], [hidden], [aria-hidden="true" i], [aria-disabled="true" i], [aria-readonly="true" i]')) return false;
    const autocomplete = el.autocomplete.toLowerCase().split(/\s+/).filter(Boolean);
    if (autocomplete.some(t => !['on','off','one-time-code'].includes(t) && !t.startsWith('section-'))) return false;
    const identity = hints(el);
    if (/user[\s_-]*(?:name|id)|\buser\b|identifier|\baccount\b|e[\s_-]*mail|password|用户名|邮箱|密码|手机号|账号/i.test(identity)) return false;
    if (!recognized(el)) {
      if (/passcode|login|sign[\s_-]*in|phone|mobile|telephone|address|credit|card|cvv|cvc|postal|zip|search/i.test(identity)) return false;
      const group = el.form || el.closest('[role="form"], dialog') || el.getRootNode();
      if (group.querySelector('input[type="password" i]')) return false;
    }
    const rect = el.getBoundingClientRect();
    if (rect.width < 2 || rect.height < 2 || !el.getClientRects().length || rect.right <= 0 || rect.bottom <= 0 || rect.left >= innerWidth || rect.top >= innerHeight) return false;
    for (let node = el; node; node = node.parentElement || node.getRootNode().host) {
      const style = getComputedStyle(node);
      if (style.visibility !== 'visible' || style.display === 'none' || style.contentVisibility === 'hidden' || Number(style.opacity) === 0 || node.matches('[inert], [hidden], [aria-hidden="true" i]')) return false;
    }
    return true;
  }
  const root = active?.getRootNode() || document;
  const inputs = Array.from(root.querySelectorAll('input')).filter(eligible);
  const isSlot = el => el.maxLength === 1;
  function segmentGroup(el) {
    for (let container = el.parentElement; container; container = container.parentElement) {
      const members = inputs.filter(input => container.contains(input));
      if (members.length === 1) continue;
      if (members.length > 8 || members.some(input => !isSlot(input) || input.form !== el.form)) break;
      if (members.length >= 6) return members;
    }
    return null;
  }
  function select() {
    if (inputs.includes(active)) return isSlot(active) ? segmentGroup(active) : [active];
    if (active?.matches('input, textarea, select, [contenteditable]:not([contenteditable="false"])')) return null;
    const candidates = inputs.filter(el => !isSlot(el) && recognized(el)).map(el => [el]);
    const seen = new Set();
    for (const el of inputs.filter(isSlot)) {
      if (seen.has(el)) continue;
      const group = segmentGroup(el);
      if (!group) continue;
      group.forEach(member => seen.add(member));
      // A row of single-character inputs is a common OTP widget even without autocomplete.
      if (group.some(recognized) || group.every(member => ['numeric','decimal'].includes(member.inputMode) || ['tel','number'].includes(member.type) || /\\d|0-9/.test(member.pattern))) candidates.push(group);
    }
    return candidates.length === 1 ? candidates[0] : null;
  }
  const fields = select();
  if (!fields) return 'field';
  if (action === 'capture') {
    globalThis.__toolsOtpSelection = {token, nodes: fields.map(el => new WeakRef(el))};
    return 'ready';
  }
  const saved = globalThis.__toolsOtpSelection;
  if (!saved || saved.token !== token || saved.nodes.length !== fields.length || saved.nodes.some((ref, i) => ref.deref() !== fields[i])) return changed;
  function fits(digits) {
    if (fields.length > 1) return fields.length === digits;
    return fields[0].maxLength < 0 || fields[0].maxLength >= digits;
  }
  if (action === 'check') return !delivery || fits(delivery.digits) ? 'ready' : 'field';
  if (action !== 'fill') return changed;
  delete globalThis.__toolsOtpSelection;
  const {code, wallDeadline, monotonicDeadline} = delivery;
  const fresh = () => Date.now() < wallDeadline && performance.timeOrigin + performance.now() < monotonicDeadline;
  if (!fresh()) return 'expired';
  if (!/^\d{6,8}$/.test(code) || !fits(code.length)) return 'field';
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
  for (const [i, el] of fields.entries()) {
    // Framework handlers can replace or disable the next slot synchronously.
    if (!currentFrame() || context.href !== location.href || !el.isConnected || !eligible(el)) return changed;
    if (!fresh()) return 'expired';
    setter.call(el, fields.length === 1 ? code : code[i]);
    el.dispatchEvent(new Event('input', {bubbles: true, composed: true}));
    el.dispatchEvent(new Event('change', {bubbles: true, composed: true}));
  }
  return 'filled';
}
