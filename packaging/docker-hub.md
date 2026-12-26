# Atoll

Atoll is a decentralized social network. Everyone runs their own instance, and their domain is their account. Learn more on [atoll.land](https://atoll.land).

## Run it

Save this as `compose.yaml` in a folder of its own, and replace `alice.example` with your own domain:

```yaml
services:
  atoll:
    image: jysperm/atoll
    restart: unless-stopped
    ports:
      - 80:80
      - 443:443
    volumes:
      - atoll:/data
    environment:
      ATOLL_DOMAIN: alice.example

volumes:
  atoll:
```

Then start it, and find the one-time setup link in its log:

```sh
docker compose up -d
docker compose logs atoll | grep setup
```

Open the link to create your passkey. It works for seven days. To get a new one, or to get back in if you ever lose your passkey, run `docker compose exec atoll atoll setup-link`.

Atoll gets its own HTTPS certificate on ports 80 and 443. If a web server in front of it handles HTTPS, set `ATOLL_LISTEN: 0.0.0.0:8080` and publish that port instead. Everything Atoll stores is in `/data`.

## Update

In the folder with `compose.yaml`:

```sh
docker compose pull && docker compose up -d
```

## Tags

`latest` is the latest release. Each release is also tagged with its version, such as `1.2.3`, and with its minor version, such as `1.2`, which always points to the latest release of it. Each is built for amd64 and arm64.

[Getting started](https://atoll.land/docs/getting-started#docker) · [Source on GitHub](https://github.com/jysperm/Atoll) · [MPL-2.0](https://github.com/jysperm/Atoll/blob/main/LICENSE)
