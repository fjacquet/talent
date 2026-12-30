import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'

const path = (relative: string) => new URL(relative, import.meta.url).pathname

test('schema.d.ts is up to date: run `npm run api` otherwise', () => {
  const fresh = execFileSync(
    process.execPath,
    [path('../../tools/api-types/node_modules/openapi-typescript/bin/cli.js'), path('../../../api/openapi.yaml')],
    { encoding: 'utf8' },
  )
  expect(readFileSync(path('./schema.d.ts'), 'utf8')).toBe(fresh)
}, 30_000)
