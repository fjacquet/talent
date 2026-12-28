import { api, ApiError } from '../api/client'
import { forget } from '../offline/copy'
import { chooseColor } from '../theme'

// Set while the server has not heard of a sign-out: the cookie is still in the browser.
const unheard = 'talent.signout'

async function logout() {
  try {
    await api.POST('/auth/logout')
  } catch (error) {
    if (!(error instanceof ApiError && error.code === 'unauthenticated')) throw error
  }
}

/** Without network, out on this device at once and on the server at the next contact. */
export async function signOut(after?: () => Promise<unknown>) {
  // Before asking the server: a lost answer must not leave the books on the device.
  await forget()
  try {
    await logout()
  } catch (error) {
    if (!(error instanceof ApiError && [0, 502, 504].includes(error.status))) throw error
    try {
      localStorage.setItem(unheard, '1')
    } catch {
      // It could not be ended later: not signed out, and said.
      throw error
    }
  }
  await after?.()
  // The next person of this device finds it as it came.
  chooseColor('green')
  // A new page: nothing of this person stays in memory.
  location.assign('/')
}

export async function endSignOut() {
  try {
    if (!localStorage.getItem(unheard)) return
  } catch {
    return
  }
  await logout()
  localStorage.removeItem(unheard)
}
