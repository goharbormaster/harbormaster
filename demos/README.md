# Demos

Runnable HarborMaster installations for trying the UI and API. Each folder
is a self-contained Docker Compose stack - pick one, start it, open the URL.

| Demo | What it shows | URL | Login |
|---|---|---|---|
| [`minimal/`](minimal/docker-compose.yml) | Single container, JSON entity store | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`sql/`](sql/docker-compose.yml) | Postgres entity store | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`redis/`](redis/docker-compose.yml) | Postgres store + Redis sessions | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`tls/`](tls/docker-compose.yml) | HTTPS with a generated self-signed certificate | https://127.0.0.1:8443 | `admin` / `harbormaster-admin` |
| [`dns/`](dns/docker-compose.yml) | Embedded authoritative DNS for the seeded fleet's domains (host port 15353) | http://127.0.0.1:8080 | `admin` / `harbormaster-admin` |
| [`sso/`](sso/docker-compose.yml) | Keycloak OIDC single sign-on (+ Redis sessions) | http://127.0.0.1:8080 | `alice` / `alicepass` (or local admin) |
| [`full/`](full/docker-compose.yml) | The whole stand: Postgres store, Redis sessions, Keycloak OIDC, OpenLDAP, HTTPS (built from this checkout) | https://127.0.0.1:8443 | `admin` / `harbormaster-admin`, `alice` / `alicepass`, `bob` / `bobpass` |

Start one:

```bash
docker compose -f demos/minimal/docker-compose.yml up -d --build
```

Every demo builds the HarborMaster image from this checkout
(`deploy/docker/Dockerfile`) and shares it through the `harbormaster:dev`
tag, so the first `--build` is the only slow one.

Stop and wipe its data:

```bash
docker compose -f demos/minimal/docker-compose.yml down -v
```

Notes:

- Every demo uses a **fixed demo Quartermaster key** so a stack restarts
  with its data intact. Never use these keys for anything real.
- Ports bind to `127.0.0.1` only; expose them deliberately.
- The `tls/` certificate is self-signed - accept the browser warning.
- The `dns/` demo publishes DNS on `127.0.0.1:15353` (UDP/TCP) and uses a
  wide recursion allow-list because Docker rewrites the client address;
  the published port is loopback-only. Query it with
  `dig @127.0.0.1 -p 15353 harbor-prod.prod.example.com`.
- Every demo is seeded with a fake fleet (`seed/`): five clusters with
  different statuses and a mixed job history (completed, failed, cancelled,
  running; app installs and uninstalls). JSON-store demos copy the seed
  files into the data volume; SQL-store demos load `seed/seed.sql` with a
  psql sidecar once HarborMaster has created its schema. Installed apps are
  live cluster data, so the seeded clusters show them through the job
  history rather than the Apps tab.
- The `sso/` demo imports a Keycloak realm with two users
  (`alice`/`alicepass`, `bob`/`bobpass`) and maps their IdP groups onto the
  `admin`/`operator` groups.
