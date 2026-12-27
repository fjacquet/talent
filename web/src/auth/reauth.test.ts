import { expect, test, vi } from 'vitest'
import { ApiError } from '../api/client'
import { retryAfter } from './reauth'

const refused = () => Promise.reject(new ApiError(403, 'reauth_required'))

test('runs the action again after a new verification', async () => {
  const action = vi.fn().mockImplementationOnce(refused).mockResolvedValue('done')
  const verify = vi.fn().mockResolvedValue(undefined)
  await expect(retryAfter(verify, action)).resolves.toBe('done')
  expect(verify).toHaveBeenCalledOnce()
  expect(action).toHaveBeenCalledTimes(2)
})

test('asks nothing when the action passes or fails for another reason', async () => {
  const verify = vi.fn()
  await expect(retryAfter(verify, async () => 1)).resolves.toBe(1)
  await expect(retryAfter(verify, () => Promise.reject(new ApiError(403, 'forbidden')))).rejects.toThrow('forbidden')
  expect(verify).not.toHaveBeenCalled()
})

test('does not run the action when the verification fails', async () => {
  const action = vi.fn().mockImplementation(refused)
  await expect(retryAfter(() => Promise.reject(new Error('cancelled')), action)).rejects.toThrow('cancelled')
  expect(action).toHaveBeenCalledOnce()
})
