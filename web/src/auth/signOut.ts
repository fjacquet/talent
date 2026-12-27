import { api, ApiError } from '../api/client'
import { forget } from '../offline/copy'

export async function signOut() {
  // Before asking the server: a lost answer must not leave the books on the device.
  await forget()
  try {
    await api.POST('/auth/logout')
  } catch (error) {
    if (!(error instanceof ApiError && error.code === 'unauthenticated')) throw error
  }
  // A new page: nothing of this person stays in memory.
  location.assign('/')
}
