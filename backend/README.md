# Backend

Go program behind `/api`. How it fits in: [docs/architecture.md](../docs/architecture.md).

```text
cmd/hub/              # "hub serve", "hub import-votes", "hub preview-publish" and "hub healthcheck"
internal/config/      # settings from environment variables
internal/database/    # connection, migrations, test databases
internal/catalogue/   # copy of the holds and old votes from the dataset
internal/hold/        # everything the API shows about a hold: values, votes, what is missing, files
internal/publish/     # copy of the confirmed identifications to the dataset
internal/vote/        # votes of visitors and accounts on holds
internal/login/       # OAuth login with Hugging Face or Google, sessions and accounts
internal/identify/    # maintainer identifications and hidden answers
internal/httpapi/     # HTTP API
```

## Commands

- `hub serve` starts the API and syncs the catalogue from Hugging Face in the background. With
  `HF_PUBLISH_TOKEN` it also publishes the confirmed identifications every day at 03:00 UTC.
- `hub import-votes` syncs the holds once and copies the old votes of the dataset into the database.
  Run it by hand after the first start, and again just before the domain moves.
- `hub preview-publish` shows what publishing would change, one line per value, and writes nothing.
  It works without a token and does not migrate or sync.
- `hub healthcheck` is used by Docker.

## Settings

| Name | |
| --- | --- |
| `PGHOST`, `PGUSER`, `PGPASSWORD`, `PGDATABASE` | Required. Database connection. |
| `PGPORT` | Default `5432` |
| `LISTEN_ADDR` | Default `:8000` |
| `PUBLIC_URL` | Required. Address of the website, for example `https://dataset.setrsoft.com`: an http or https address without a path. The visitor cookie is Secure on https, and it is the one origin allowed to write from another origin. |
| `HF_OAUTH_CLIENT_ID`, `HF_OAUTH_CLIENT_SECRET` | Optional. Hugging Face OAuth app credentials. Both must be set together; the provider is offered only when both are set. |
| `GOOGLE_OAUTH_CLIENT_ID`, `GOOGLE_OAUTH_CLIENT_SECRET` | Optional. Google OAuth app credentials. Both must be set together; the provider is offered only when both are set. |
| `MAINTAINERS` | Optional. Comma-separated Hugging Face user IDs (24 hexadecimal characters each) of the maintainers. Find the ID: `_id` in `https://huggingface.co/api/users/<name>/overview`. Empty means nobody is a maintainer. |
| `HF_PUBLISH_TOKEN` | Optional. Hugging Face token with write access to only the dataset `setrsoft/climbing-holds`. Empty means publishing is off and nothing is ever written. See [docs/deployment.md](../docs/deployment.md). |

The callback address of an OAuth app is `PUBLIC_URL` + `/api/login/<provider>/callback`, for example
`http://localhost:5176/api/login/huggingface/callback` in development or
`https://dataset.setrsoft.com/api/login/google/callback` in production.

## Tests

Each database test creates its own database and removes it afterwards. Without `PGHOST` they are skipped.

```bash
docker compose up -d --wait hub-db
cd backend
PGHOST=127.0.0.1 PGPORT=5434 PGUSER=hub PGPASSWORD=development PGDATABASE=hub go test -race ./...
golangci-lint run
```

## Change the database

Add a file with the next number to `internal/database/migrations/`, with an `Up` and a `Down` part. It runs when the
backend starts. Never change a migration that is already on `main`.
