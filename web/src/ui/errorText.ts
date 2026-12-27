import type { TFunction } from 'i18next'
import { ApiError } from '../api/client'

const passkey: Record<string, string> = {
  NotAllowedError: 'passkeyCancelled',
  AbortError: 'passkeyCancelled',
  InvalidStateError: 'passkeyExists',
  NotSupportedError: 'passkeyUnsupported',
  SecurityError: 'passkeyUnsupported',
}

/** The sentence for a failed request or a failed passkey request. */
export function errorText(t: TFunction, error: unknown): string {
  if (error instanceof ApiError) return t(`error_${error.code}`, { defaultValue: t('error_internal') })
  return t(passkey[(error as Error).name] ?? 'passkeyFailed')
}
