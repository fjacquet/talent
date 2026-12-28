// The text of the QR code in a picture, read on the device. Loaded only once a picture is chosen.
import { decodeQR } from 'qr/decode.js'

/** Larger pictures, as a phone takes them, are read at this size. */
const side = 1600

export async function readImage(file: Blob): Promise<string | undefined> {
  try {
    const bitmap = await createImageBitmap(file)
    const scale = Math.min(1, side / Math.max(bitmap.width, bitmap.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(bitmap.width * scale)
    canvas.height = Math.round(bitmap.height * scale)
    const context = canvas.getContext('2d')!
    // A transparent ground would read as black.
    context.fillStyle = 'white'
    context.fillRect(0, 0, canvas.width, canvas.height)
    context.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    bitmap.close()
    // What the library advises for a picture rather than a camera: every retry.
    return decodeQR(context.getImageData(0, 0, canvas.width, canvas.height), { effort: Infinity, timeLimit: Infinity })
  } catch {
    // Not a picture, or no code in it.
    return undefined
  }
}
