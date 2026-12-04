import {fill} from './autofill.mjs';

async function start() {
  const choice = await chrome.runtime.sendMessage(location.hash.slice(1));
  if (!choice) return window.close();
  document.querySelector('#origin').textContent = choice.context.origin;
  const list = document.querySelector('#accounts');
  let selected = false;
  for (const {id, issuer, account} of choice.accounts) {
    const item = document.createElement('li');
    const button = document.createElement('button');
    button.type = 'button';
    const name = document.createElement('strong');
    name.textContent = issuer || account || '未命名账号';
    button.append(name);
    if (issuer && account) {
      const label = document.createElement('small');
      label.textContent = account;
      button.append(label);
    }
    button.addEventListener('click', async () => {
      if (selected) return;
      selected = true;
      try { await fill(choice, id); } catch { /* The page or session may have changed. */ }
      finally { window.close(); }
    });
    item.append(button);
    list.append(item);
  }
}

start().catch(() => window.close());
