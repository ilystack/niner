# Optional PostgreSQL deployment

The [standard Docker Compose setup](../README.md#docker-compose) runs Niner with SQLite in one container. Use the [Compose file in this directory](./docker-compose.yml) only if you want PostgreSQL. It runs Niner as `router` and PostgreSQL as `db`, with database files in the `pgdata` volume. The gateway reads `DATABASE_URL` before `DB_PATH`.

## Start a new deployment

From `deploy/`, create a private `.env` with unique values for `POSTGRES_PASSWORD` and `INITIAL_PASSWORD`. The Compose file embeds the database password in a URL, so use a URL-safe password such as a random hex string. Then run `docker compose up -d`.

## Update Niner only

Back up the database first. Use the original `deploy/` directory, project name and `.env`. Keep both passwords unchanged. Run `docker compose ps db` and confirm that the database is healthy before continuing.

```sh
docker compose pull router && docker compose up -d --no-deps router
docker compose ps
```

This leaves the database service running. Avoid `docker compose down -v` because it removes the database volume.

## Migrate from SQLite

### CLI

```bash
# 1. Dump SQLite to JSONL (read-only, safe to run on a live gateway)
niner db export --from ~/.niner/db/data.sqlite --out ./migrate/

# 2. Load into PostgreSQL (idempotent: re-runs are safe)
niner db import --to "postgres://router:pw@localhost:5432/router?sslmode=disable" --from ./migrate/
```

### Cutover

1. Stop traffic to the gateway (`systemctl stop niner` or `docker stop`).
2. Run `niner db export` against the last SQLite file.
3. Run `niner db import` against the new PostgreSQL instance.
4. Set `DATABASE_URL`; remove/comment `DB_PATH`.
5. Start the gateway.
6. Verify `GET /api/connections` and `GET /api/usage`; the boot log should read
   `database engine: postgres`.

**Rollback**: unset `DATABASE_URL`, restart. The SQLite file is never touched.

### Docker (no local CLI needed)

Stop the old gateway and back up its SQLite directory. This example assumes the file is at `~/.niner/db/data.sqlite` on the host. If you used the root Compose stack, first copy the database directory from its data volume and adjust the source mount below.

```bash
cd deploy/
cp -n .env.example .env
$EDITOR .env                         # set POSTGRES_PASSWORD and INITIAL_PASSWORD

docker compose up -d --wait db &&
  docker compose run --rm --no-deps --entrypoint sh -v "$HOME/.niner/db:/sqlite-src:ro" router \
    -c 'niner db export --from /sqlite-src/data.sqlite --out /tmp/migrate/ &&
           niner db import --to "$DATABASE_URL" --from /tmp/migrate/' &&
  docker compose up -d router
```

The temporary container mounts the SQLite directory read-only and keeps the JSONL export inside the container until it exits.
