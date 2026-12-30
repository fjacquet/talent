// Prints the licence texts of the code shipped in the image: `npm run licences` writes them to
// public/, and an e2e test fails when that file is out of date. Needs `npm ci` and Go.
import { execFileSync } from 'node:child_process'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const web = fileURLToPath(new URL('.', import.meta.url))
// Development dependencies whose code still ends up in the build or in the service worker.
const shipped = ['vite-plugin-pwa']
// Listed as dependencies, but nothing of them reaches the browser.
const typesOnly = /^(@types\/.*|csstype|typescript|@typescript\/typescript-.*|@napi-rs\/canvas.*)$/

const texts = (dir) =>
  readdirSync(dir)
    .filter((file) => /^(licen[cs]e|copying|notice|patents)/i.test(file))
    .sort()
    .map((file) => readFileSync(join(dir, file), 'utf8').replaceAll('\r\n', '\n').trim())

function section(name, found) {
  if (!found.length) throw new Error(`no licence text for ${name}`)
  return `${'='.repeat(78)}\n${name}\n${'='.repeat(78)}\n\n${found.join('\n\n')}\n`
}

const go = (args, env) => execFileSync('go', args, { cwd: join(web, '..'), env: { ...process.env, ...env }, encoding: 'utf8' }).trim()
// The image is built for Linux, without cgo.
const modules = go(
  ['list', '-deps', '-f', '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}', './cmd/talent'],
  { GOOS: 'linux', CGO_ENABLED: '0' },
)
const goroot = go(['env', 'GOROOT'])
// Some installations keep the licence of Go one level above GOROOT.
const standard = [goroot, join(goroot, '..')].find((dir) => existsSync(join(dir, 'LICENSE')))
const server = [
  section('Go standard library and runtime', standard ? [readFileSync(join(standard, 'LICENSE'), 'utf8').trim()] : []),
  ...[...new Set(modules.split('\n').filter(Boolean))].sort().map((line) => {
    const [name, dir] = line.split('\t')
    return section(name, texts(dir))
  }),
  // Its formula of the instalment is taken over in internal/loan.
  section('github.com/razorpay/go-financial v1.1.0 (part)', [readFileSync(join(web, '../internal/loan/LICENSE-go-financial'), 'utf8').trim()]),
]

const lock = JSON.parse(readFileSync(join(web, 'package-lock.json'), 'utf8'))
const browser = Object.entries(lock.packages)
  .map(([path, { version, dev }]) => ({ path, version, dev, name: path.split('node_modules/').pop() }))
  .filter(({ path, name, dev }) => path && !typesOnly.test(name) && (!dev || shipped.includes(name)))
  .sort((a, b) => (a.path < b.path ? -1 : 1))
  .map(({ path, name, version }) => {
    // client-only is published by the React repository without its licence file.
    const dir = name === 'client-only' ? 'node_modules/react' : path
    return section(`${name} ${version}`, texts(join(web, dir)))
  })

process.stdout.write(['Talent: licences of the third-party software it contains.\n', ...server, ...browser].join('\n'))
