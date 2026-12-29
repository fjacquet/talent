import { expect, test } from 'vitest'
import { named, type Category } from './queries'

test('starting categories follow the interface, the others keep their name', () => {
  const look = { sense: 'expense', icon: 'tag', color: 'slate' } as const
  const list: Category[] = [
    { ...look, id: '1', name: 'Groceries', names: { fr: 'Courses', en: 'Groceries', de: 'Einkäufe', it: 'Spesa' } },
    { ...look, id: '2', name: 'Vélo' },
  ]
  expect(named('fr')(list).map((c) => c.name)).toEqual(['Courses', 'Vélo'])
  expect(named('en')(list).map((c) => c.name)).toEqual(['Groceries', 'Vélo'])
})
