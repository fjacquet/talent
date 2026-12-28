import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'
import { useSession } from '../auth/session'
import { budgetsQuery } from '../budgets/queries'
import { today } from '../lib/dateInput'
import { useOffline } from '../offline/Offline'
import { countTodo } from './model'

/** What is left to do, with its number once both readings are there; nothing without network. */
export function useTodo() {
  const { space } = useSession()
  const offline = useOffline()
  const day = today()
  const todo = useQuery({
    queryKey: ['todo', space.id, day],
    enabled: !offline,
    queryFn: async () => (await api.GET('/spaces/{space}/todo', { params: { path: { space: space.id } } })).data!,
  })
  const budgets = useQuery({ ...budgetsQuery(space.id, day), enabled: !offline })
  const count = !offline && todo.data && budgets.data ? countTodo(todo.data, budgets.data) : undefined
  return { todo, budgets, count }
}

/** How many things are left to do; undefined while it is not known. */
export const useTodoCount = () => useTodo().count
