// The QR codes of a picture or of a PDF, read on the device. Loaded only once a file is chosen: its libraries are heavy.
import { getDocument, GlobalWorkerOptions, PasswordException } from 'pdfjs-dist'
import worker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import wasm from 'zxing-wasm/reader/zxing_reader.wasm?url'
import { prepareZXingModule, readBarcodes } from 'zxing-wasm/reader'
import { BillError, billsIn, type Bill } from './bill'

GlobalWorkerOptions.workerSrc = worker
prepareZXingModule({ overrides: { locateFile: () => wasm } })

/** The longest side of what is read, a page or a picture. */
const side = 2000
const most = { bytes: 20_000_000, pages: 50 }

async function codes(width: number, height: number, draw: (canvas: HTMLCanvasElement) => Promise<unknown> | void) {
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(width))
  canvas.height = Math.max(1, Math.round(height))
  const context = canvas.getContext('2d', { willReadFrequently: true })!
  // A transparent ground would read as black.
  context.fillStyle = 'white'
  context.fillRect(0, 0, canvas.width, canvas.height)
  await draw(canvas)
  const found = await readBarcodes(context.getImageData(0, 0, canvas.width, canvas.height), { formats: ['QRCode'], tryHarder: true })
  return found.map((code) => code.text)
}

async function ofPicture(file: Blob) {
  const bitmap = await createImageBitmap(file)
  const scale = Math.min(1, side / Math.max(bitmap.width, bitmap.height))
  const [width, height] = [bitmap.width * scale, bitmap.height * scale]
  try {
    return await codes(width, height, (canvas) => canvas.getContext('2d')!.drawImage(bitmap, 0, 0, canvas.width, canvas.height))
  } finally {
    bitmap.close()
  }
}

async function ofPdf(file: Blob) {
  const task = getDocument({ data: new Uint8Array(await file.arrayBuffer()) })
  try {
    const pdf = await task.promise
    if (pdf.numPages > most.pages) throw new BillError('billTooLarge')
    const texts: string[] = []
    // One page after the other: a phone has little memory.
    for (let n = 1; n <= pdf.numPages; n++) {
      const page = await pdf.getPage(n)
      const { width, height } = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({ scale: side / Math.max(width, height) })
      texts.push(...(await codes(viewport.width, viewport.height, (canvas) => page.render({ canvas, viewport }).promise)))
      page.cleanup()
    }
    return texts
  } catch (error) {
    if (error instanceof PasswordException) throw new BillError('billLocked')
    throw error
  } finally {
    await task.destroy()
  }
}

/** The bills of a file, at least one; what keeps it from being read is a BillError. */
export async function readBills(file: Blob): Promise<Bill[]> {
  if (file.size > most.bytes) throw new BillError('billTooLarge')
  const pdf = (await file.slice(0, 5).text()) === '%PDF-'
  const texts = await (pdf ? ofPdf(file) : ofPicture(file)).catch((error) => {
    throw error instanceof BillError ? error : new BillError('billUnreadable')
  })
  return billsIn(texts)
}
