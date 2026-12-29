// What is followed apart from the budget of the month: the projects of the family, and one of them with its operations.
import { useQuery } from '@tanstack/react-query'
import { CircleCheck, ListPlus, Pencil, Plus, RotateCcw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { accountsQuery, useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { Bar } from '../budgets/Bar'
import { some } from '../budgets/model'
import { parseAmountInput, typedAmount } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { OperationDays } from '../operations/OperationRow'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { useWide } from '../ui/useWide'
import { projectsQuery, standing, type Project } from './queries'

type Amount = Project['amount']
const money = (m?: Amount) => (m ? <Money value={m.amount} currency={m.currency} /> : '—')

function Left({ project }: { project: Project }) {
  const { t } = useTranslation()
  const left = standing(project)?.left
  if (!left) return <>—</>
  return (
    <span className={left.isNegative() ? 'left over' : 'left'}>
      {t(left.isNegative() ? 'overBy' : 'leftToSpend')} <Money value={left.abs().toFixed()} currency={project.amount.currency} />
      {some(project.planned) && `, ${t('plannedIncluded')}`}
    </span>
  )
}

export function Projects() {
  const { t } = useTranslation()
  const { space } = useSession()
  const wide = useWide()
  const query = useQuery(projectsQuery(space.id))
  const [making, setMaking] = useState(false)
  const lists = [query.data?.filter((p) => !p.closed) ?? [], query.data?.filter((p) => p.closed) ?? []]
  return (
    <Page title={t('projects')} actions={[{ label: t('newProject'), icon: Plus, onPress: () => setMaking(true) }]}>
      {!query.data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <p className="hint">{t('projectsHint')}</p>
          {!query.data.length && (
            <Card className="empty">
              <p>{t('noProjects')}</p>
              <Button variant="primary" onPress={() => setMaking(true)}>
                {t('newProject')}
              </Button>
            </Card>
          )}
          {lists.map(
            (list, done) =>
              list.length > 0 && (
                <section key={done} aria-label={t(done ? 'projectsDone' : 'projects')}>
                  {!!done && <h2>{t('projectsDone')}</h2>}
                  {wide ? <Table projects={list} /> : <Cards projects={list} />}
                </section>
              ),
          )}
        </>
      )}
      {making && <ProjectForm onClose={() => setMaking(false)} />}
    </Page>
  )
}

/** To read on a phone. */
function Cards({ projects }: { projects: Project[] }) {
  return (
    <ul className="card list budget-lines">
      {projects.map((p) => (
        <li key={p.id}>
          <Link to={`/projects/${p.id}`}>
            <span className="name">{p.name}</span>
            <span>
              {money(p.spent)}
              <span className="hint"> / </span>
              {money(p.amount)}
            </span>
            <Bar share={standing(p)?.share ?? 0} over={standing(p)?.left.isNegative() ? 'over' : undefined} />
            <Left project={p} />
          </Link>
        </li>
      ))}
    </ul>
  )
}

/** To compare on a computer. */
function Table({ projects }: { projects: Project[] }) {
  const { t } = useTranslation()
  return (
    <div className="card table-scroll">
      <table className="projects">
        <thead>
          <tr>
            <th scope="col">{t('project')}</th>
            {(['projectAmount', 'projectSpent', 'projectPlanned', 'projectLeft'] as const).map((name) => (
              <th key={name} scope="col">
                {t(name)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {projects.map((p) => (
            <tr key={p.id}>
              <th scope="row">
                <Link to={`/projects/${p.id}`}>{p.name}</Link>
              </th>
              <td>{money(p.amount)}</td>
              <td>{money(p.spent)}</td>
              <td>{money(p.planned)}</td>
              <td>
                <Left project={p} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function ProjectPage() {
  const { t } = useTranslation()
  const { id } = useParams()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const projects = useQuery(projectsQuery(space.id))
  const { books, queries } = useBooks(space.id)
  // shortcut: one page of 500, and a link to the whole list; page it here if a project ever holds more.
  const operations = useQuery({
    queryKey: ['operations', space.id, 'project', id],
    queryFn: async () => (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query: { project: id, limit: 500 } } })).data!,
  })
  const [asking, setAsking] = useState<'edit' | 'delete'>()
  const { error, run } = useAction()
  const project = projects.data?.find((p) => p.id === id)
  const params = { path: { space: space.id, id: id! } }
  const set = (closed: boolean) =>
    void run(async () => {
      await api.PATCH('/spaces/{space}/projects/{id}', { params, body: { closed } })
      await refresh()
    })
  if (!project || !books || !operations.data) {
    return (
      <Page title={t('project')}>
        <BackLink />
        {projects.data && !project ? <p className="card">{t('error_not_found')}</p> : <Pending queries={[projects, operations, ...queries]} />}
      </Page>
    )
  }
  return (
    <Page
      title={project.name}
      eyebrow={project.closed ? t('projectClosed') : undefined}
      head={
        <div className="budget-answer">
          <span className="budget-lead">
            {money(project.spent)} {t('spentOf')} {money(project.amount)}
          </span>
          <span className="budget-pair">
            <span>
              {t('stillPlannedLine')} {money(project.planned)}
            </span>
            <Left project={project} />
          </span>
          <Bar share={standing(project)?.share ?? 0} over={standing(project)?.left.isNegative() ? 'over' : undefined} />
        </div>
      }
      actions={[
        { label: t('edit'), icon: Pencil, onPress: () => setAsking('edit') },
        project.closed
          ? { label: t('projectReopen'), icon: RotateCcw, onPress: () => set(false) }
          : { label: t('projectEnd'), icon: CircleCheck, onPress: () => set(true) },
        { label: t('delete'), icon: Trash2, onPress: () => setAsking('delete') },
      ]}
    >
      <BackLink />
      <ErrorMessage error={error} />
      {!project.closed && (
        <Link to="/operations" state={{ selecting: true }} className="button primary">
          <ListPlus aria-hidden="true" />
          {t('projectAdd')}
        </Link>
      )}
      <p className="hint">{t('projectReads')}</p>
      {operations.data.operations.length ? (
        <div className="operations">
          <OperationDays operations={operations.data.operations} today={today()} level="h2" total={operations.data.count} space={space.id} {...books} />
          {operations.data.next_cursor && <Link to={`/operations?project=${project.id}`}>{t('seeAll')}</Link>}
        </div>
      ) : (
        <Card className="empty">
          <p>{t('projectEmpty')}</p>
        </Card>
      )}
      {asking === 'edit' && <ProjectForm project={project} onClose={() => setAsking(undefined)} />}
      {asking === 'delete' && (
        <Confirm
          title={t('deleteTitle', { name: project.name })}
          confirm={t('projectDelete')}
          onClose={() => setAsking(undefined)}
          onConfirm={async () => {
            await api.DELETE('/spaces/{space}/projects/{id}', { params })
            navigate('/projects', { replace: true })
            await refresh()
          }}
        >
          <p>{t('projectDeleteText')}</p>
        </Confirm>
      )}
    </Page>
  )
}

function ProjectForm({ project, onClose }: { project?: Project; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const navigate = useNavigate()
  const { busy, error, run } = useAction()
  const accounts = useQuery(accountsQuery(space.id)).data?.accounts ?? []
  const currencies = [...new Set(accounts.filter((a) => !a.closed).map((a) => a.currency))]
  const [name, setName] = useState(project?.name ?? '')
  const [text, setText] = useState(project ? typedAmount(project.amount.amount, i18n.language) : '')
  const [chosen, setCurrency] = useState(project?.amount.currency)
  const [asked, setAsked] = useState(false)
  const currency = chosen ?? currencies[0] ?? 'CHF'
  const parsed = parseAmountInput(text, currency, 'income')
  const refusal = 'error' in parsed ? (text.trim() ? amountError(t, parsed.error, text, currency) : t('amountRequired')) : /[1-9]/.test(parsed.amount.amount) ? undefined : t('amountRequired')
  return (
    <Dialog title={t(project ? 'edit' : 'newProject')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          setAsked(true)
          if (busy || refusal || 'error' in parsed) return
          void run(async () => {
            const body = { name, amount: parsed.amount }
            if (project) await api.PATCH('/spaces/{space}/projects/{id}', { params: { path: { space: space.id, id: project.id } }, body })
            else navigate(`/projects/${(await api.POST('/spaces/{space}/projects', { params: { path: { space: space.id } }, body })).data!.id}`)
            onClose()
            await refresh()
          })
        }}
      >
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" hint={project ? undefined : t('projectNameHint')} />
        <Field label={t('projectAmount')} value={text} onChange={setText} autoComplete="off" inputProps={{ inputMode: 'decimal' }} error={asked ? refusal : undefined} />
        {!project && currencies.length > 1 && (
          <label className="field">
            <span>{t('currency')}</span>
            <select value={currency} onChange={(event) => setCurrency(event.target.value)}>
              {currencies.map((c) => (
                <option key={c}>{c}</option>
              ))}
            </select>
          </label>
        )}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
