import {prepare, fill} from './autofill.mjs';

const choices = new Map();
const running = new Set();

// Transfer the captured document and field to the picker once, before the worker sleeps.
chrome.runtime.onMessage.addListener((token, sender, respond) => {
  if (typeof token !== 'string' || sender.url !== chrome.runtime.getURL(`popup.html#${token}`)) return;
  const choice = choices.get(token);
  choices.delete(token);
  respond(choice ?? null);
});

async function activate(tab) {
  if (running.has(tab.id)) return;
  running.add(tab.id);
  try {
    const choice = await prepare(tab);
    if (!choice) return;
    if (choice.accounts.length === 1) {
      await fill(choice, choice.accounts[0].id);
      return;
    }
    const token = choice.context.token;
    choices.set(token, choice);
    try {
      await chrome.action.setPopup({tabId: tab.id, popup: `popup.html#${token}`});
      await chrome.action.openPopup({windowId: tab.windowId});
    } finally {
      setTimeout(() => choices.delete(token), 10000);
      await chrome.action.setPopup({tabId: tab.id, popup: ''});
    }
  } finally {
    running.delete(tab.id);
  }
}

chrome.action.onClicked.addListener(tab => { activate(tab).catch(() => {}); });
