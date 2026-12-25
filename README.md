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
Endpoint page. With HTTPS certificates enabled in the tailnet, gyrouter gets one by itself and sends
browsers to it; clients can go on using plain HTTP, which Tailscale encrypts anyway.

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

The default image carries Node, git, tmux and bubblewrap for the CLI credentials, and no
vendor's CLI: each credential installs its own, below. `docker build --target slim`
is a 40 MB image for a router that only talks to HTTP APIs.

A model server on the same machine, such as Ollama, is at `host.docker.internal` from inside the
container. On Linux it has to listen on more than 127.0.0.1, and the container needs the `extra_hosts`
line that `docker-compose.yml` has as a comment. To the container that machine is another one: programs
there always need a key, and the admin UI can be made private only from your tailnet.

A model server on another machine of your tailnet needs no more than Tailscale switched on here: its
address is `http://box.your-tailnet.ts.net:11434`, by its full name.

## CLIs and their sandboxes

A CLI is asked the way an API is: it answers, and the tools it can call are the ones the client sent.
Its own are taken away, so it has no shell and opens no files. **Let it use its own tools**, on the
credential, gives them back: whoever has an API key can then have it run commands in its sandbox and
send its login elsewhere. A program run at a terminal, over tmux, keeps the tools it has.

**Opt out of telemetry and training**, in the settings, is on from the start. The CLIs are then started
with their telemetry off, and OpenRouter is told to leave out the providers that collect what they are sent.
`agy` has a switch for it only as an agent, so it is run as `agy acp`; reading its usage still reports.

Whether a vendor trains on a subscription is set in the account, which the credential's page leads to. For
Antigravity gyrouter sees to it: before it first asks `agy`, and after a sign-in, it opens `/config` in tmux
and switches **Enable Telemetry** off, for the whole account. A credential where it cannot see it off is not
used. Some models want it on, and are not to be had then. Custom endpoints, agents and scripts do as they
please.

Everything a CLI credential has is in one directory, `cli/<id>` in the data directory: the CLI itself,
its login and its settings. So several accounts of one vendor run side by side, each signed in and
updated by itself, and all of it outlives a new container. The credential's page installs the CLI,
shows its version, updates it, and has a terminal to sign it in. The conversations a CLI keeps are
cleared within two hours, and the directory of a deleted credential at the next start.

The CLI, its terminal and its updates run in a sandbox. There they have that directory, the programs of
the system to read, and the network: not gyrouter's data, another account, anybody's home or the services
of the machine. The first of these that works is used, or the one picked on the credential, which offers
no others. Where none works, a CLI does not run until its sandbox is set to none.

| | In the default image, Coolify included | On the machine itself |
|---|---|---|
| bubblewrap | with `--cap-add SYS_ADMIN --security-opt seccomp=unconfined` | Linux, once installed |
| Landlock | on a host with Linux 5.13 or newer | Linux 5.13 or newer |
| Seatbelt | — | macOS |
| Docker, a container for each CLI | — | with Docker, and only when picked |
| To install the CLIs | nothing to set up | npm; for agy, curl |
| Programs at a terminal, and Antigravity | nothing to set up | tmux |

- In Landlock agy cannot have its own tools: its shell wants a terminal, which is not there.
- On Docker Desktop for Mac, Landlock does not work in a data directory mounted from the Mac.
- In Seatbelt a CLI can see the names of files everywhere, and not what is in them.
- Whatever is picked, no CLI gets at the keychain of a Mac: its login is a file in its directory, as on
  Linux.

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
