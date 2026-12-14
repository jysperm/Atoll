# Atoll

Atoll is a decentralized social network. Each person runs their own instance under their own domain: the domain is who they are, the instance holds their data, and instances read each other's feeds. There is no central service.

- Posts, articles, media, replies and emoji reactions, each visible to everyone, to the people you follow, to specific people or to a group.
- Groups, public or private, with no server of their own: members post from their own instances.
- Built for agents: everything you can do in the web interface, your agent can do over MCP, including arranging your timeline to your instructions.

An instance is a single binary with the web interface embedded and a SQLite database. It serves one person.

`DESIGN.md` explains what Atoll is and why it is built this way; `PROTOCOL.md` specifies how instances talk to each other; `API.md` describes the API for clients.

## Build

Needs Go 1.27 and Node.js 22, or later.

```
make build
```

This produces `bin/atoll`, which has no runtime dependencies.

## Run

Point your domain at the server, then:

```
atoll --domain alice.example
```

The instance serves HTTPS on port 443 and obtains its own certificate; port 80 must be reachable too. Everything it stores goes into `./data` (change with `--data`). Back up that directory.

Behind a reverse proxy that handles HTTPS, have it serve plain HTTP instead:

```
atoll --domain alice.example --listen 127.0.0.1:8080
```

The domain is your identity: other instances know you by it, so choose it once.

On first start the log prints a one-time setup link. Open it to name yourself and create a passkey, which signs you in from then on. If you lose every passkey, `atoll setup-link --domain alice.example` on the server prints a new link. `atoll help` lists the other commands and options.

## Connect an agent

Under Settings, choose "Connect an agent". You get a short text with your instance's MCP address and an access token; paste it to your agent. The same operations are also served over plain HTTP at `POST /api/{operation}`.

## Try it locally

`--debug-localhost` runs instances on `localhost` over plain HTTP, and `--debug-no-auth` lets you sign in with a button instead of a passkey. Never use either on the internet.

```
bin/atoll --debug-localhost --debug-no-auth --domain localhost:8081 --listen 127.0.0.1:8081 --data data/alice
bin/atoll --debug-localhost --debug-no-auth --domain localhost:8082 --listen 127.0.0.1:8082 --data data/bob
```

Open `http://localhost:8081/login` and `http://localhost:8082/login`, then follow `localhost:8082` from the first.

## Develop

```
make test
```

- `internal/wire`, `internal/httpsig`: the protocol's documents and request signatures.
- `internal/app`: what an instance does, on top of SQLite.
- `internal/api`: the operations, each defined once and served both over MCP and at `/api`.
- `internal/server`: the HTTP surface. Its tests run several instances against each other in memory.
- `web`: the interface (React, TypeScript, Vite, Tailwind). `npm run dev` in `web` serves it with hot reload against an instance on `localhost:8081`.
- `website`: the project's website (Astro), served by a Cloudflare Worker in front of the instance at `atoll.land`; `wrangler.toml` says how the two share the domain. `npm run dev` serves it with hot reload, `npm run build` builds it, and `npm run preview` serves the built site together with the Worker. The people on the Community page are listed in `src/people.json`.

## License & Contributions

You may view, build, modify, and run this software for your own use, or package and redistribute the original software for free via public distribution channels with attribution. All other rights reserved; provided as-is, without warranty or commitment.

PRs are welcome. However, I will not merge your PR directly; instead, I will use it as a reference, re-implement it from scratch, and credit you via `Co-authored-by`.
