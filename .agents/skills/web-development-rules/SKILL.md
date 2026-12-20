---
name: "web-development-rules"
description: "Apply whenever writing, editing, reviewing, refactoring, debugging, or optimizing web frontends and web apps — Vue, Quasar, TypeScript, Pug, Sass and Bun projects, their backends, and their Docker Compose deployment."
---

# Web development rules

Also you MUST load the `anti-bloat` and `beautiful-song` skills before starting — these rules assume both.

New web apps use the house stack below; an existing app keeps the stack it has. On the web, bloat mostly arrives as dependencies, layers and folders — each one earns its place or stays out.

## Stack

- Bun is the package manager and the runtime: `bun install`, `bun run`, `bunx`. Commit `bun.lock`; no npm, yarn or pnpm commands in a Bun project
- Quasar + Vue 3 + TypeScript, built by Vite through the Quasar CLI. Templates in Pug, styles in indented Sass (`.sass`, never SCSS)
- shared state is a plain module — a `reactive` object and the functions that change it, imported where it's used; no store library. Vue Router in history mode, with an index fallback on the server rather than hash routing
- a Quasar SPA for web apps and portals, Quasar's Capacitor integration for mobile, Wails for desktop — the same frontend in all three. Not Electron: it ships Chromium and Node inside every app, for bigger downloads, more memory and slower starts; only on an explicit override
- icons from a free set bundled with the app: Material Symbols through `@quasar/extras`. No icon CDN at runtime
- `fetch()` for your own API — no SDK, no axios; PocketBase's own client when PocketBase is the backend
- the backend is Go on its standard HTTP stack (go-development-rules). SQLite when the app needs persistence; PocketBase when its built-in auth, admin, realtime and files fit the app; no database when it doesn't need one. Docker to run it, Compose when there's more than one service

## Naming and formatting

- Prettier formats on save, with the house config below; ESLint lints but never formats (`@vue/eslint-config-prettier/skip-formatting`). Leave `pugSemi` unset: the Pug plugin rejects `true`, and unset it follows `semi`
- no semicolons. Prettier puts the rare defensive `;` in front of a line that starts with `(`, `[` or a backtick — leave it there
- two spaces per indent in all web code; LF, a final newline, no trailing whitespace (`.editorconfig`)
- camelCase for variables and functions, PascalCase for types and components, UPPER_SNAKE_CASE for real constants. Component files are named after the component (`DevicesPage.vue`); a store module is `stores/devices.ts`, exporting `devices`
- `is`/`has`/`can` prefixes for status checks: `isEmpty`, `hasData`
- short names in short scopes — `n`, `q`, `e`, `idx` in a callback; no `I`-prefixed interfaces, no `Service`, `Manager` or `Helper` names
- single-file components in the order `<template lang="pug">`, `<script setup lang="ts">`, `<style lang="sass" scoped>`
- Pug: Quasar components as tags, classes chained (`.row.items-center.q-mb-md`), attributes on one line while they fit and one per line after that; `//-` comments, which never reach the page
- a function reads as steps with an empty line between them — inside blocks too. A step is whatever belongs together by meaning: related declarations, a check and what it guards, an action with its cleanup. Not an empty line after every statement or block: a run of similar checks or defaults stays one step, even when each is a braced block. A closing `}` usually ends a step, so an empty line follows it unless the next line still belongs to it. Empty lines aren't bloat; Prettier keeps one where you put it and never adds any. In `<script setup>`, an empty line between the groups: imports; library calls like `useRoute()`; state; computed values; functions; lifecycle hooks
- Prettier wraps every line longer than the print width, and its wrapping is what makes code unreadable — a call exploded one argument per line, a condition broken over five lines. So don't hand it long lines: name an intermediate value, put a long literal in a constant, give a repeated command a small helper. A line that would wrap is a line to rewrite. Prettier also breaks any chain of three or more calls onto separate lines — keep a chain to two calls or name the step in between
- an opening brace or bracket stays on the line that opens it — `run('git', [`, `write(file, {`, `items.map(item => {`. Prettier keeps it there when the object, array or callback is the last argument, so pass the big one last. There's no fixed form beyond that: the code should read well, not look like a ceremony
- `function` declarations for named functions, arrows for callbacks
- related one-line declarations share one `const`, separated by commas: `const cache = root + '/.cache', output = cache + '/gui'`. One group per meaning — the paths together, the counts together. A value that spans lines gets its own `const`
- paths with forward slashes, joined with `+` or a template — Windows accepts `/`. `path` only for what needs it: `resolve`, `dirname`, `basename`, `isAbsolute`
- instead of string concatenation, you can also use a template literal where appropriate
- early `return`, `continue`, `break` or `throw` instead of nesting — in functions and in loops
- a single-statement body needs no braces while the whole statement fits on one line — `if (!q) return devices.list`. Once the condition or the body spans lines, use braces; never stack unbraced statements (`for` → `if` → `throw`)
- a bare `true`/`false` argument that doesn't read at the call site becomes a small named function — `stop(true)` turns into `interrupt()` — and past a handful of parameters a function takes one options object

```json
{
  "semi": false,
  "singleQuote": true,
  "printWidth": 100,
  "tabWidth": 2,
  "trailingComma": "es5",
  "arrowParens": "avoid",
  "plugins": ["@prettier/plugin-pug"],
  "pugAttributeSeparator": "none",
  "pugSingleQuote": false
}
```

A script, not this:

```ts
for await (const file of new Bun.Glob('**/*').scan(dist))
  if (
    (await Bun.file(path.join(dist, file)).slice(0, 128).text()).startsWith(
      'version https://git-lfs.github.com/spec/v1\n'
    )
  )
    throw new Error(`Unresolved Git LFS asset: ${file}`)

run(
  'git',
  [
    '-c',
    'user.name=Fixture',
    '-c',
    'user.email=fixture@example.invalid',
    'commit',
    '-qm',
    'broken build',
  ],
  repository
)
```

but this:

```ts
const LFS_POINTER = 'version https://git-lfs.github.com/spec/v1\n'

for await (const file of new Bun.Glob('**/*').scan(dist)) {
  const blob = Bun.file(dist + '/' + file)
  const head = await blob.slice(0, 128).text()
  if (head.startsWith(LFS_POINTER)) throw new Error(`Unresolved Git LFS asset: ${file}`)
}

const identity = ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid']
run('git', [...identity, 'commit', '-qm', 'broken build'], repository)
```

One request helper, a store, and a page:

```ts
// src/api/http.ts
export async function api<T = void>(path: string, init?: RequestInit): Promise<T> {
  const method = init?.method ?? 'GET'
  const res = await fetch(`/api${path}`, init)
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status}`)

  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}
```

```ts
// src/stores/devices.ts
import { reactive } from 'vue'
import { Notify } from 'quasar'
import { api } from 'src/api/http'

export type Device = {
  id: string
  name: string
  status: 'up' | 'down' | 'restarting'
}

export const devices = reactive({ list: [] as Device[], loading: false })

export async function fetchDevices() {
  devices.loading = true
  try {
    devices.list = await api<Device[]>('/devices')
  } finally {
    devices.loading = false
  }
}

export async function restartDevice(id: string) {
  await api(`/devices/${id}/restart`, { method: 'POST' })

  const device = devices.list.find(d => d.id === id)
  if (device) device.status = 'restarting'
}

// a status push from the backend's WebSocket
export function applyStatus(id: string, status: Device['status']) {
  const device = devices.list.find(d => d.id === id)
  if (!device) return

  if (device.status === 'restarting' && status === 'up')
    Notify.create({ message: `${device.name} is back up`, type: 'positive' })

  device.status = status
}
```

```vue
<template lang="pug">
q-page(padding)
  .row.items-center.q-mb-md
    .text-h6 Devices
    q-space
    q-input(v-model="search" dense outlined clearable placeholder="Search")

  q-table(:rows="filtered" :columns="columns" :loading="devices.loading" row-key="id" flat)
    template(#body-cell-actions="props")
      q-td(:props="props")
        q-btn(
          flat
          dense
          icon="sym_o_refresh"
          :disable="props.row.status === 'restarting'"
          @click="restartDevice(props.row.id)"
        )
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { devices, fetchDevices, restartDevice } from 'src/stores/devices'

const search = ref<string | null>('')

const columns = [
  { name: 'name', label: 'Name', field: 'name', align: 'left' as const, sortable: true },
  { name: 'status', label: 'Status', field: 'status', align: 'left' as const },
  { name: 'actions', label: '', field: 'id' },
]

const filtered = computed(() => {
  const q = search.value?.toLowerCase()
  if (!q) return devices.list

  return devices.list.filter(
    d => d.name.toLowerCase().includes(q)
  )
})

onMounted(fetchDevices)
</script>
```

## Language use

- strict TypeScript, with types living next to the code that uses them — inline, or beside the store, component or API module. No `types/` folder with 40 interfaces for API responses. `unknown` where outside data enters, narrowed once; no `any`
- Composition API with `<script setup>` only — no Options API, no class components
- let TypeScript infer what it can: annotate parameters and exported boundaries, not every local
- template literals, not `+` chains — the template shows the output's shape at a glance; a single `+` like `root + '/.cache'` is fine
- components are small and single-purpose — no god-components with 500 lines of template. Extract one when a page gets hard to follow, not in advance
- use Quasar's components as intended — `q-table`, `q-dialog`, `Notify`, `Loading`, the grid and spacing classes — and don't rebuild what Quasar already provides. Custom CSS only for what its classes can't say
- data flows page → store → API module: pages never call `fetch` themselves, one small module per backend area owns the requests and their types, and WebSocket reconnect and dispatch live in one place
- stores are small, typed, per-domain modules; state that only one component needs stays in that component. Logic two components share is a plain exported function with a plain name
- `const devices = useDevices()` for an object that's the same on every call is an import dressed up as a call — import it. Call a library's `useX()` only where it requires it, and take its importable form when it has one: `Notify.create()` from `quasar`, not `useQuasar()` and `$q.notify()`. Your own `use…` functions only for what really belongs to a component — state made per instance, or setup that cleans up on unmount; everything else is named for what it does: `formatDate`, `fetchDevices`
- no barrel files (`index.ts` that re-exports everything) — import from the actual file
- a module you call many functions from is imported whole — `import fs from 'node:fs'`, then `fs.readFileSync(...)` — not as a list of names that Prettier stacks one per line
- no getters and setters around a plain field, and no `computed` that only returns one — read the field
- the backend owns durable state and long-running operations: after a reload or reconnect the UI rehydrates from a status endpoint, and progress arrives over the WebSocket — push, not polling
- dependencies earn their place: `Intl` before a date or number library, `fetch` before axios, Quasar before a second UI kit or a CSS framework, a `reactive` module before a state library, a plain function before lodash
- `async`/`await`, not `.then` chains; `try`/`finally` around a loading flag; catch an error only where something can be done about it, and show it once

## Performance

- routes lazy-load their pages: `component: () => import('pages/DevicesPage.vue')`
- `computed` over watchers that copy state; `shallowRef` for large data replaced wholesale; virtual scrolling for long lists (`q-virtual-scroll`, `q-table`'s `virtual-scroll`)
- look at what a dependency adds to the bundle before adding it

## Backend and deployment

- in development, Quasar's hot-reload server proxies API and WebSocket calls explicitly to a Go backend that also runs on its own in a mockable local mode
- production is same-origin: the built SPA embedded in the Go binary (`go:embed`) when one artifact is useful, or served beside it behind the container's proxy — with the history fallback either way. Version metadata comes from the build, never from a second hand-kept copy
- **Docker Compose: directory mounts only.** Bind-mount directories, never individual files. Docker auto-creates a missing bind-mount source as a directory: if you file-mount `./foo/bar.yml` and `bar.yml` isn't on disk yet (first deploy, git clone race, stale failed deploy), Docker creates `bar.yml` as an empty directory and the path is poisoned — the file can never be laid down over the directory, and every subsequent deploy fails. This bites repeatedly on deploy platforms like Coolify. Mount the parent directory (`./foo:/container/path:ro`) and point the container's config at `/container/path/bar.yml`. An auto-created empty parent is harmless
- **No named volumes for stateful data.** Use bind-mounted directories (`./data:/data`) so state is visible on the host and survives `docker compose down -v`. Named volumes hide state in `/var/lib/docker/volumes`, where it's easy to lose on rebuilds

## Tests

- Vitest for store and API modules; Playwright for the flows that matter
- a successful build is not a working page: open the changed path in a real browser and look — console, network, phone and desktop widths

## Working style

- write self-documenting code. Comments where the reasoning isn't obvious, or where something that looks like a mistake must stay; history belongs in git, not in the source. Always ask why you're adding something — no cargo cult
- before writing a helper or a component, check whether the project or Quasar already has one
- keep files sensibly sized: split by what the code does instead of growing multi-thousand-line monsters, but don't fragment it into confetti either
- no security theatre and no defensive theatre: the backend validates every request where it enters; the UI validates for the user's convenience, not for safety. Code that fails loudly is easier to fix than code that hides failure
- trust your own code: data validated where it entered isn't checked again — no `?.` or `??` fallbacks on values that can't be missing, no error text for branches that can't happen
- prune what your change left unused: imports, components, styles, and dependencies in `package.json`
- respect the code already written and match its style, even where you'd do it differently
- surgical changes only: every changed line should trace to what was asked, for a reason you understand. Don't touch unrelated code for cosmetic purposes — the extra diff noise risks breaking things. Don't "improve" adjacent code, comments, or formatting as a side effect; never remove code or comments you don't fully understand; if you notice a genuine problem nearby, mention it instead of silently fixing it. Do clean up what your own change made unused, and when replacing something, replace it — don't leave the old path behind "just in case". If in doubt, confirm first
- fight over-engineering: horizontal slop (copy-paste) and vertical slop (abstraction stacked on abstraction) are both failures — the anti-bloat skill holds the full manifesto, and it applies here
- don't run with silent assumptions: when a request is ambiguous, state the interpretation you're taking; push back when a simpler approach exists
- if something is already implemented better than the plan suggests, say so and keep the better version — update the plan, don't make the code worse

## Preferred tools

Bun; the Quasar CLI on Vite; Prettier with `@prettier/plugin-pug`; an ESLint flat config with `eslint-plugin-vue`, type-checked `typescript-eslint` and the Pug template tokenizer; `vue-tsc` for type checking; `vite-plugin-checker` to surface type and lint errors in the dev server.
