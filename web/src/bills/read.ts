// The text of the QR code in a picture, read on the device. Loaded only once a picture is chosen.
import { decodeQR } from 'qr/decode.js'

/**
 * The longest side of each reading, in turn: the decoder misses some sharp pictures at one size and reads
 * them at another. Larger pictures, as a phone takes them, are reduced; smaller ones are not enlarged.
 */
const sides = [1600, 1200, 800]

export async function readImage(file: Blob): Promise<string | undefined> {
  try {
    const bitmap = await createImageBitmap(file)
    const longest = Math.max(bitmap.width, bitmap.height)
    for (const side of new Set(sides.map((s) => Math.min(s, longest)))) {
      const canvas = document.createElement('canvas')
      canvas.width = Math.round((bitmap.width * side) / longest)
      canvas.height = Math.round((bitmap.height * side) / longest)
      const context = canvas.getContext('2d')!
      // A transparent ground would read as black.
      context.fillStyle = 'white'
      context.fillRect(0, 0, canvas.width, canvas.height)
      context.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
      try {
        // What the library advises for a picture rather than a camera: every retry.
        const text = decodeQR(context.getImageData(0, 0, canvas.width, canvas.height), { effort: Infinity, timeLimit: Infinity })
        bitmap.close()
        return text
      } catch {
        // No code read at this size: the next one.
      }
    }
    bitmap.close()
  } catch {
    // Not a picture.
  }
  return undefined
}
