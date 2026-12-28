import type { TFunction } from 'i18next'
import { expect, test } from 'vitest'
import { ApiError } from '../api/client'
import { errorText, PasskeyError } from './errorText'

const t = ((key: string) => key) as TFunction

test('a passkey sentence for a passkey ceremony only', () => {
  const refused = new DOMException('no', 'NotAllowedError')
  expect(errorText(t, new PasskeyError(refused))).toBe('passkeyCancelled')
  expect(errorText(t, new PasskeyError(new Error('WebAuthn is not supported in this browser')))).toBe('passkeyFailed')
  expect(errorText(t, refused)).toBe('failed')
  expect(errorText(t, new ApiError(422, 'unreadable_file'))).toBe('error_unreadable_file')
})
