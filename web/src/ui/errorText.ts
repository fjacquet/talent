import type { TFunction } from 'i18next'
import { ApiError } from '../api/client'

const passkey: Record<string, string> = {
  NotAllowedError: 'passkeyCancelled',
  AbortError: 'passkeyCancelled',
  InvalidStateError: 'passkeyExists',
  NotSupportedError: 'passkeyUnsupported',
  SecurityError: 'passkeyUnsupported',
}

/** A passkey ceremony that failed: only then is the passkey to blame. */
export class PasskeyError extends Error {
  constructor(cause: unknown) {
    super('passkey', { cause })
    this.name = (cause as Error).name
  }
}

/** The sentence for a failed request, a failed passkey ceremony or anything else. */
export function errorText(t: TFunction, error: unknown): string {
  if (error instanceof ApiError) return t(`error_${error.code}`, { defaultValue: t('error_internal') })
  if (error instanceof PasskeyError) return t(passkey[error.name] ?? 'passkeyFailed')
  return t('failed')
}
