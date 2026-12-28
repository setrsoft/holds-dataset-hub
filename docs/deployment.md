# Deployment

`dataset.setrsoft.com` runs on Coolify. The old static website is still published to GitHub Pages by
[`deploy_registry.yml`](../.github/workflows/deploy_registry.yml) on every change on `main`, until adding holds works
with the backend.

## Coolify

Create a new Docker Compose resource for this repository. It is separate from the SetRsoft resource and has its own
database.

1. Compose file: `/docker-compose.prod.yml`.
2. Settings:

   | Name | |
   | --- | --- |
   | `POSTGRES_PASSWORD` | Required. Create it with `openssl rand -hex 32`. It only takes effect when the database is created. |
   | `PUBLIC_URL` | Address of the website, for example `https://dataset.setrsoft.com`. Default `https://dataset.setrsoft.com`. |
   | `VITE_HF_OAUTH_CLIENT_ID` | Client ID of the Hugging Face OAuth app for the Add hold page. Public. |
   | `VITE_ANONYMOUS_UPLOAD_URL` | Service that receives holds sent without an account. Public. |
   | `HF_OAUTH_CLIENT_ID`, `HF_OAUTH_CLIENT_SECRET` | Hugging Face OAuth app for voting login. Both must be set together. |
   | `GOOGLE_OAUTH_CLIENT_ID`, `GOOGLE_OAUTH_CLIENT_SECRET` | Google OAuth app for voting login. Both must be set together. |
   | `MAINTAINERS` | Comma-separated Hugging Face user IDs of the maintainers (24 hexadecimal characters each). Find the ID: `_id` in `https://huggingface.co/api/users/<name>/overview`. Empty means nobody is a maintainer. |
   | `HF_PUBLISH_TOKEN` | Optional. Token that lets the backend write confirmed identifications to the dataset. See [Publishing to Hugging Face](#publishing-to-hugging-face). |

3. Give the domain to `hub-web`, port 80. `hub-backend` and `hub-db` must not have one.
4. Turn on daily backups before the database holds real votes, and try to restore one. The database is the only place
   where votes are kept.
5. After the first start, copy the votes of the old website into the database. Do it once more just before the domain
   moves, for votes made in the meantime. The container has no shell, so run this on the server itself:

   ```bash
   docker exec <hub-backend container> /hub import-votes
   ```

`scripts/check-production-stack.sh` builds and starts this file on your computer, checks it and removes it again.

## Publishing to Hugging Face

Once a day at 03:00 UTC the backend copies the confirmed identifications to the dataset in a single
commit, and only when something changed. It writes nothing without a token.

1. Create a token at [huggingface.co/settings/tokens](https://huggingface.co/settings/tokens), type
   "Fine-grained", with write access to only the dataset `setrsoft/climbing-holds`.
2. Before setting it, see what would be published. The container has no shell, so run this on the
   server itself:

   ```bash
   docker exec <hub-backend container> /hub preview-publish
   ```

   It prints one line per changed value and writes nothing.
3. Set `HF_PUBLISH_TOKEN` in the Coolify settings of this resource only. Never set it on a test
   copy: two databases would overwrite each other in the same dataset.

`docker-compose.prod.yml` passes the token through, empty by default. `docker-compose.yml` does not,
so development can never write to the dataset.

## Creating the OAuth apps

### Hugging Face

1. Go to [huggingface.co/settings/applications/new](https://huggingface.co/settings/applications/new) and create a new OAuth app.
2. Set the callback address to `PUBLIC_URL` + `/api/login/huggingface/callback`, for example:
   - Localhost: `http://localhost:5176/api/login/huggingface/callback`
   - Production: `https://dataset.setrsoft.com/api/login/huggingface/callback`
3. Copy the client ID and client secret into `HF_OAUTH_CLIENT_ID` and `HF_OAUTH_CLIENT_SECRET`.

The hub asks only for the `openid profile` scopes, never for write access to someone's Hugging Face account.

### Google

1. Go to [console.cloud.google.com/apis/credentials](https://console.cloud.google.com/apis/credentials) and create
   OAuth credentials (Web application).
2. Add an authorized redirect URI: `PUBLIC_URL` + `/api/login/google/callback`, for example:
   - Localhost: `http://localhost:5176/api/login/google/callback`
   - Production: `https://dataset.setrsoft.com/api/login/google/callback`
3. Copy the client ID and client secret into `GOOGLE_OAUTH_CLIENT_ID` and `GOOGLE_OAUTH_CLIENT_SECRET`.

The hub asks only for the `openid profile` scopes. No email address is requested or stored.
