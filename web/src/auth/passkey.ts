// The two halves of each WebAuthn ceremony, around the browser's own request.
import {
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { api } from '../api/client'
import { announceSignIn } from './tabs'
import { PasskeyError } from '../ui/errorText'

// The contract only says "object" for these.
const ceremony = <T>(asked: Promise<T>) =>
  asked.catch((error: unknown) => {
    throw new PasskeyError(error)
  })

export const assert = async (options: unknown) =>
  (await ceremony(startAuthentication({ optionsJSON: options as PublicKeyCredentialRequestOptionsJSON }))) as object as Record<string, never>

export const register = async (options: unknown) =>
  (await ceremony(startRegistration({ optionsJSON: options as PublicKeyCredentialCreationOptionsJSON }))) as object as Record<string, never>

export async function signIn() {
  const { data } = await api.POST('/auth/login/begin')
  const credential = await assert(data!.publicKey)
  await api.POST('/auth/login/finish', { body: { credential } })
  announceSignIn()
}

export async function verifyAgain() {
  const { data } = await api.POST('/auth/reauth/begin')
  const credential = await assert(data!.publicKey)
  await api.POST('/auth/reauth/finish', { body: { credential } })
}

export async function addPasskey() {
  const { data } = await api.POST('/me/credentials/begin')
  const credential = await register(data!.publicKey)
  await api.POST('/me/credentials/finish', { body: { credential } })
}

/** The user handle of the passkeys: the bytes of the person's id, as base64url. */
const userHandle = (id: string) =>
  btoa(String.fromCharCode(...id.replaceAll('-', '').match(/../g)!.map((byte) => parseInt(byte, 16))))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replace(/=+$/, '')

// Newer than the types of TypeScript 5.
type Signals = { signalAllAcceptedCredentials?: (options: { rpId: string; userId: string; allAcceptedCredentialIds: string[] }) => Promise<void> }

/**
 * Tells the device which keys still open Talent, so that it stops offering a removed one. Where the browser
 * cannot, or will not, nothing is said: the key is removed all the same.
 */
export async function signalKeys(user: string) {
  const browser = window.PublicKeyCredential as unknown as Signals | undefined
  if (!browser?.signalAllAcceptedCredentials) return
  try {
    const { data } = await api.GET('/me/credentials')
    await browser.signalAllAcceptedCredentials({
      rpId: location.hostname,
      userId: userHandle(user),
      allAcceptedCredentialIds: data!.credentials.map((key) => key.id),
    })
  } catch {
    // A hint only.
  }
}
