import { createWorker, OEM, PSM } from 'tesseract.js'
import workerUrl from 'tesseract.js/dist/worker.min.js?url&no-inline'
import coreUrl from 'tesseract.js-core/tesseract-core-lstm.wasm.js?url&no-inline'
import englishUrl from '@tesseract.js-data/eng/4.0.0_best_int/eng.traineddata.gz?url&no-inline'

export async function recognizeMnemonicImage(file, signal) {
  signal.throwIfAborted()
  const sameOrigin = path => {
    const url = new URL(path, window.location.href)
    if (url.origin !== window.location.origin) throw new Error('OCR 资源必须同源。')
    return url.href
  }

  let worker
  let rejectJob
  const interrupted = new Promise((_, reject) => { rejectJob = reject })
  const abort = () => rejectJob(new Error('OCR 已取消。'))
  signal.addEventListener('abort', abort, { once: true })
  let finished = false
  try {
    const init = createWorker('eng', OEM.LSTM_ONLY, {
      workerPath: sameOrigin(workerUrl), corePath: sameOrigin(coreUrl),
      langPath: new URL('.', sameOrigin(englishUrl)).href,
      workerBlobURL: false, cacheMethod: 'none', errorHandler: abort,
    }).then(async instance => {
      if (finished) { await instance.terminate(); return }
      worker = instance
      await worker.setParameters({ tessedit_pageseg_mode: PSM.SINGLE_BLOCK })
      const result = await worker.recognize(file)
      return result.data.text
    })
    return await Promise.race([init, interrupted])
  } finally {
    finished = true
    signal.removeEventListener('abort', abort)
    await worker?.terminate()
  }
}
