# gyrouter

An LLM router in one Go binary. Clients talk to it in the OpenAI or the Anthropic dialect;
it sends each request to the credentials a model names, falling back from one that fails to
the next, and translates on the way. A policy says which comes first: the top one, each in
turn, by weight, at random, the same one for a whole conversation, or the least busy.

A credential is anything that answers: an HTTP API, an account signed in with a device code,
or a vendor's CLI run in a sandbox. Claude, Codex and Antigravity subscriptions go through
their own CLIs and nothing else.

On loopback it adds about 60 µs to a stream's first byte, piped or translated
(`go test -bench Stream ./internal/proxy`).

The admin UI is on the same port: the endpoint and its keys, credentials, models,
policies, a chat with any model, the request log, analytics and quotas.

## Run it

With Go 1.27 and [Bun](https://bun.sh), or else [with Docker](#docker):

```sh
cd web && bun install && bun run build && cd ..
go build -o gyrouter .
GYROUTER_PASSWORD=change-me ./gyrouter
```

Open http://localhost:8080 and paste what you have: a key, a URL, a vendor's curl command or an
`.env` with the keys of several. Each becomes a credential, and its models are there to import; or
start from a preset. The Endpoint page then makes the key and has a snippet for each client:

```sh
curl http://localhost:8080/v1/chat/completions -H "Authorization: Bearer $KEY" \
  -d '{"model": "glm-5.4", "messages": [{"role": "user", "content": "Hello"}]}'
```

The address works with or without `/v1` on the end, for OpenAI-style and Anthropic-style clients
alike.

Coming from 9router, drop its backup on that first page. Subscriptions that are
reached through a CLI here, such as Claude and Codex, are left out and to be added as that; a
Grok account has to sign in again. The API keys of 9router go on working: with
it stopped and `LISTEN=:20128`, clients keep their address too.

| Variable | Default | |
|---|---|---|
| `LISTEN` | `:8080`; `127.0.0.1:8080` with built-in TLS | plain HTTP listener |
| `DATA_DIR` | `./data` (`/data` in the image) | config, database, CLI homes, certificates, tailscale |
| `GYROUTER_PASSWORD` | — | admin password on first start, or its bcrypt hash; otherwise one is generated and logged once |
| `ACME_DOMAINS` | — | comma-separated; serves `:443` with Let's Encrypt certificates, `:80` redirects |
| `ACME_EMAIL` | — | account contact |
| `ACME_DIRECTORY` | Let's Encrypt | another CA's directory, such as Let's Encrypt's staging one |
| `TS_AUTHKEY` | — | joins the tailnet with this key instead of a link to open, once Tailscale is switched on |
| `TS_CONTROL_URL` | Tailscale | another control server, such as Headscale |

Everything else is set in the UI. Tailscale, Funnel included, is switched on from the
Endpoint page.

A forgotten password: stop gyrouter, take `password` out of `settings` in `config.json` in the data
directory, and start it again. It takes `GYROUTER_PASSWORD`, or logs a new one, as on a first start.
In a container of the default image, on Coolify too, run
`sed -i '/^    "password":/d' /data/config.json` in its terminal and restart it at once.

A private admin UI that is out of reach is opened the same way: take out `privateAdmin`.

## Docker

Uncomment `ports` in `docker-compose.yml`, which Coolify has no use for, and start it:

```sh
GYROUTER_PASSWORD=change-me docker compose up -d
```

The password is read on the first start only; without one, `docker compose logs` shows the one
generated. A bcrypt hash of it does as well; in a compose file or `.env` each `$` of the hash is written
`$$`. To update, `git pull && docker compose up -d --build`. To back up, stop gyrouter and copy
`data`: the config exported in the settings has no CLI logins, log or chats.

The default image carries Node, git, tmux, bubblewrap and the Docker CLI for the CLI
credentials, and no vendor's CLI: each credential installs its own, below. `docker build --target slim`
is a 40 MB image for a router that only talks to HTTP APIs.

A model server on the same machine, such as Ollama, is at `host.docker.internal` from inside the
container. On Linux it has to listen on more than 127.0.0.1, and the container needs the `extra_hosts`
line that `docker-compose.yml` has as a comment. To the container that machine is another one: programs
there always need a key, and the admin UI can be made private only from your tailnet.

A model server on another machine of your tailnet needs no more than Tailscale switched on here: its
address is `http://box.your-tailnet.ts.net:11434`, by its full name.

## CLIs and their sandboxes

Everything a CLI credential has is in one directory, `cli/<id>` in the data directory: the CLI itself,
its login, settings and history. So several accounts of one vendor run side by side, each signed in and
updated by itself, and all of it outlives a new container. The credential's page installs the CLI,
shows its version, updates it, and has a terminal to sign it in.

The CLI, its terminal and its updates run in a sandbox. They can write to that directory only, and see
neither gyrouter's data, nor another account, nor anybody's home. The first of these that works is used, or
the one picked on the credential:

- **bubblewrap** on Linux. In Docker it needs `--cap-add SYS_ADMIN --security-opt seccomp=unconfined`.
- **Landlock** on Linux 6.2 or newer needs nothing. On Docker Desktop for Mac it cannot see into a
  bind-mounted data directory, and gyrouter falls back to no sandbox there.
- **Seatbelt** on a Mac needs nothing. Whatever is picked, no CLI gets at the keychain there: its login is
  a file in its directory, as on Linux.
- **Docker**, a container for each, only when picked.

## Behind nginx or Caddy

Traffic from outside is told from this machine's own by the forwarded address, which nginx sends
only when told to. Without it everyone counts as local, and gets past a private admin UI.

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    client_max_body_size 64m;
    proxy_read_timeout 10m;
}
```

Caddy needs only `reverse_proxy 127.0.0.1:8080`. Keep the plain port off the network: publish
it as `127.0.0.1:8080:8080` in `docker-compose.yml`, or without Docker set `LISTEN=127.0.0.1:8080`.

## Coolify

- Build pack **Dockerfile**, port `8080`, a domain on the application. Coolify's proxy
  terminates TLS; leave `ACME_DOMAINS` unset.
- Or build pack **Docker Compose** with `docker-compose.yml` as it is, and the domain as
  `https://llm.example.net:8080`, which tells Coolify's proxy the port inside the container.
- Persistent storage at `/data`.
- Switch **Consistent Container Names** on: a rolling update would run two instances on one
  data directory.
- `GYROUTER_PASSWORD` as an environment variable.

## Licence

[MIT](LICENSE), © 2026 George Yohng. The fonts in the UI are under the SIL Open Font License.
