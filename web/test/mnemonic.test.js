import test from 'node:test'
import assert from 'node:assert/strict'
import * as mnemonic from '../src/mnemonic.js'
import { isMnemonicPin, createMnemonicKey, migrateMnemonicKey, unlockMnemonicKey, encryptWords, decryptWords, parsePastedWords } from '../src/mnemonic.js'

test('paste preserves case, repeated words and explicit positions', () => {
  const words = ['Sample', '演示', 'Sample']
  for (const input of ['Sample\t演示\nSample', '1. Sample\n2. 演示\n3. Sample', '1 Sample   2 演示   3 Sample', '1）Sample 2）演示 3）Sample']) {
    assert.deepEqual(parsePastedWords(input), words)
  }
  for (const invalid of ['', '1.a 3.b', '1.a 1.b', '1.a b', 'a 2.b', '1.a 2.', '1.a 2.b 3.c 5.d', 'a'.repeat(257)]) assert.throws(() => parsePastedWords(invalid))
})


test('OCR accepts only a complete matching list without guessing or reordering', () => {
  assert.deepEqual(mnemonic.parseOcrWords('1. Alpha\n2. beta', 2), ['Alpha', 'beta'])
  assert.deepEqual(mnemonic.parseOcrWords('Alpha beta', 2), ['Alpha', 'beta'])
  for (const text of ['1. alpha 3. beta', '2. alpha 1. beta', '1. alpha 1. beta', 'alpha be7a', 'alpha beta gamma', 'alpha']) {
    assert.throws(() => mnemonic.parseOcrWords(text, 2))
  }
})

test('original image shares authenticated encryption and survives byte-for-byte', async () => {
  const { key } = await createMnemonicKey('003914')
  const entry = { id: crypto.randomUUID(), platform: 'Fixture', account: 'Demo', count: 1 }
  const image = { type: 'image/png', data: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a/TkAAAAASUVORK5CYII=' }
  const sealed = await encryptWords(key, entry, ['Synthetic'], image)
  assert.deepEqual((await mnemonic.decryptMnemonic(key, entry, sealed)).image, image)
  assert.deepEqual(await decryptWords(key, entry, sealed), ['Synthetic'])
  await assert.rejects(mnemonic.decryptMnemonic(key, { ...entry, account: 'Other' }, sealed))
  await assert.rejects(encryptWords(key, entry, ['Synthetic'], { ...image, type: 'image/svg+xml' }))
  await assert.rejects(encryptWords(key, entry, ['Synthetic'], { ...image, data: 'A'.repeat(180000) }))
})

test('legacy entry ciphertext opens through its new PIN after checking the old password', async () => {
  const config = {"salt": "oJBt4ijev10loJ2rXjqZLA==", "iv": "/dlvB9AnALnOdEME", "ciphertext": "+YVQZ6kpjkg9ki7eXftcLD/UkVbe+hj4yYoCF39KV1rd"}
  const entry = {"id": "28b3ddca-690d-46b2-bdf8-ada61826767f", "platform": "QA", "account": "Demo", "count": 2}
  const sealed = {"iv": "0kjLbqUtPvrZuJ8z", "ciphertext": "UE5BrSx5cCSAPG4f2oP6BobslelP23GEvX/0IXlAYbj9RjRnvClP"}
  await assert.rejects(migrateMnemonicKey('incorrect', '014289', config))
  const migrated = await migrateMnemonicKey('synthetic legacy fixture', '014289', config)
  assert.equal(migrated.key.extractable, false)
  const restored = await unlockMnemonicKey('014289', migrated.config)
  assert.deepEqual(await decryptWords(restored, entry, sealed), ['Synthetic', 'Fixture'])
})

test('six-digit PIN authenticates both data and account context', async () => {
  const password = '003914', words = ['Example', 'Sample', 'Example']
  for (const invalid of ['12345', '1234567', '00ab12', '１２３４５６', '123456\n', 123456]) {
    assert.equal(isMnemonicPin(invalid), false)
    await assert.rejects(createMnemonicKey(invalid))
  }
  const { key, config } = await createMnemonicKey(password)
  assert.equal(config.mode, 'pin')
  assert.equal(key.extractable, false)
  const entry = { id: crypto.randomUUID(), platform: 'Test', account: 'Example', count: 3 }
  const sealed = await encryptWords(key, entry, words)
  assert.notEqual(sealed.iv, (await encryptWords(key, entry, words)).iv)
  assert.deepEqual(await decryptWords(await unlockMnemonicKey(password, config), entry, sealed), words)
  await assert.rejects(unlockMnemonicKey('003915', config))
  for (const changed of [{id: crypto.randomUUID()}, {account: 'Different'}, {platform: 'Other'}, {count: 4}]) {
    await assert.rejects(decryptWords(key, {...entry, ...changed}, sealed))
  }
})
