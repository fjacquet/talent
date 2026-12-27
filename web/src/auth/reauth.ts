import { ApiError } from '../api/client'
import { verifyAgain } from './passkey'

export async function retryAfter<T>(verify: () => Promise<unknown>, action: () => Promise<T>): Promise<T> {
  try {
    return await action()
  } catch (error) {
    if (!(error instanceof ApiError && error.code === 'reauth_required')) throw error
    await verify()
    return action()
  }
}

/** For a sensitive action: `reauth(() => api.POST(...))` asks for the passkey when the server wants it. */
export const useReauth = () => <T>(action: () => Promise<T>) => retryAfter(verifyAgain, action)
