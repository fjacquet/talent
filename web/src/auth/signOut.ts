import { api, ApiError } from '../api/client'

export async function signOut() {
  try {
    await api.POST('/auth/logout')
  } catch (error) {
    if (!(error instanceof ApiError && error.code === 'unauthenticated')) throw error
  }
  // A new page: nothing of this person stays in memory.
  location.assign('/')
}
