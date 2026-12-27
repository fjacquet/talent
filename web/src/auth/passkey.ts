// The two halves of each WebAuthn ceremony, around the browser's own request.
import {
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { api } from '../api/client'
import { announceSignIn } from './tabs'

// The contract only says "object" for these.
export const assert = async (options: unknown) =>
  (await startAuthentication({ optionsJSON: options as PublicKeyCredentialRequestOptionsJSON })) as object as Record<string, never>

export const register = async (options: unknown) =>
  (await startRegistration({ optionsJSON: options as PublicKeyCredentialCreationOptionsJSON })) as object as Record<string, never>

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
