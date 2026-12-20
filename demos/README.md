# Demos

Runnable HarborMaster installations for trying the UI and API. Each folder
is a self-contained Docker Compose stack - pick one, start it, open the URL.

| Demo | What it shows | URL | Login |
|---|---|---|---|
| [`minimal/`](minimal/docker-compose.yml) | Single container, JSON entity store | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`sql/`](sql/docker-compose.yml) | Postgres entity store | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`redis/`](redis/docker-compose.yml) | Postgres store + Redis sessions | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`tls/`](tls/docker-compose.yml) | HTTPS with a generated self-signed certificate | https://127.0.0.1:8443 | `admin` / `harbormaster-admin` |
| [`sso/`](sso/docker-compose.yml) | Keycloak OIDC single sign-on (+ Redis sessions) | http://127.0.0.1:8080 | `alice` / `alicepass` (or local admin) |
| [`full/`](full/docker-compose.yml) | The whole stand: Postgres store, Redis sessions, Keycloak OIDC, OpenLDAP, HTTPS (built from this checkout) | https://localhost:8443 | `admin` / `harbormaster-admin`, `alice` / `alicepass`, `bob` / `bobpass` |

Start one:

```bash
docker compose -f demos/minimal/docker-compose.yml up -d
```

The `full/` demo builds the image from this checkout, so use
`docker compose -f demos/full/docker-compose.yml up -d --build` there.

Stop and wipe its data:

```bash
docker compose -f demos/minimal/docker-compose.yml down -v
```

Notes:

- Every demo uses a **fixed demo Quartermaster key** so a stack restarts
  with its data intact. Never use these keys for anything real.
- Pin the image with `HARBORMASTER_IMAGE`, e.g.
  `HARBORMASTER_IMAGE=ghcr.io/goharbormaster/harbormaster:1.0.2`.
- Ports bind to `127.0.0.1` only; expose them deliberately.
- The `tls/` certificate is self-signed - accept the browser warning.
- The `sso/` demo imports a Keycloak realm with two users
  (`alice`/`alicepass`, `bob`/`bobpass`) and maps their IdP groups onto the
  `admin`/`operator` groups.
