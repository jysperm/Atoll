# Atoll

Atoll is a decentralized social network. Each person runs their own instance under their own domain: the domain is who they are, the instance holds their data, and instances read each other's feeds. There is no central service.

- Posts, articles, media, replies and emoji reactions, each visible to everyone, to the people you follow, to specific people or to a group.
- Groups, public or private, with no server of their own: members post from their own instances.
- Discovery without a central service: find public posts by what they mean, in any language, through an index that instances keep together.
- Built for agents: everything you can do in the web interface, your agent can do over MCP.

An instance is a single binary that serves one person, with the web interface and the database built in.

## Documentation

- [Getting started](https://atoll.land/docs/getting-started): install Atoll and set up your own instance.
- [How Atoll works](https://atoll.land/docs/how-it-works): the ideas behind it.
- [FAQ](https://atoll.land/docs/faq)

In this repository, [`DESIGN.md`](DESIGN.md) explains what Atoll is and why it is built this way, [`PROTOCOL.md`](PROTOCOL.md) specifies how instances talk to each other, [`DISCOVERY.md`](DISCOVERY.md) how they find public posts together, and [`API.md`](API.md) describes the API for clients.

## Build and run locally

Needs Go 1.27 and Node.js 22, or later.

```
make build
bin/atoll --debug-localhost --debug-no-auth --domain localhost:8081 --listen 127.0.0.1:8081 --data data/alice
```

Open `http://localhost:8081/login` and sign in with the button. The debug options turn off HTTPS and passkeys, so never use them on the internet.

`make test` runs the tests. The instance is in `internal`, its web interface in `web` and the project's website in `website`; `npm run dev` in either of the last two serves it with hot reload, in `web` against the instance started above.

## License & Contributions

Atoll is open source under the [Mozilla Public License 2.0](LICENSE). The Atoll name and logo are not covered by it: feel free to use the name to say that your project works with or is based on Atoll, but please give modified versions a name of their own, and don't make them look official.

Third-party components remain under their own licenses. Run `atoll licenses` for the full notices.

PRs are welcome. However, I will not merge your PR directly; instead, I will use it as a reference, re-implement it from scratch, and credit you via `Co-authored-by`.
