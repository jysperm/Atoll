# Atoll

Atoll is a decentralized social network. Each person runs their own instance under their own domain: the domain is who they are, the instance holds their data, and instances read each other's feeds. There is no central service.

- Posts, articles, media, replies, likes and reposts, each visible to everyone, to the people you follow, to specific people or to a group.
- Groups, public or private, with no server of their own: members post from their own instances.
- Built for agents: everything you can do in the web interface, your agent can do over MCP, including arranging your timeline to your instructions.

An instance is a single binary with the web interface embedded and a SQLite database. It serves one person.

`DESIGN.md` explains what Atoll is and why it is built this way; `PROTOCOL.md` specifies how instances talk to each other.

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

Add `https://{domain}/mcp` to your agent as a remote MCP server. The first connection sends you to your instance to approve it. For agents and scripts that cannot do that, create an access token under Settings and send it as a bearer token.

The same operations are served over plain HTTP at `POST /api/{operation}`.

## Try it locally

Development mode runs instances on `localhost` over plain HTTP, with sign-in by a button instead of a passkey. Never use it on the internet.

```
bin/atoll --dev --domain localhost:8081 --listen 127.0.0.1:8081 --data data/alice
bin/atoll --dev --domain localhost:8082 --listen 127.0.0.1:8082 --data data/bob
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
