# Contributing

Thank you for helping. There are two ways, and only one of them needs code.

## Help with the holds

Use the website, [dataset.setrsoft.com](https://dataset.setrsoft.com/): add a hold, or say which brand, model, type or
size a hold is. Questions about the data itself belong in the
[discussions of the dataset](https://huggingface.co/datasets/setrsoft/climbing-holds/discussions).

Only add scans and photos you made yourself or are allowed to share. The dataset is published under
[CC-BY-SA-4.0](https://creativecommons.org/licenses/by-sa/4.0/).

## Help with the code

For a small fix, open a pull request directly. For anything bigger, open an
[issue](https://github.com/setrsoft/holds-dataset-hub/issues) first, so nobody works on something that does not fit.
[docs/architecture.md](docs/architecture.md) explains how the parts fit together and what is still missing.

### Run it

You need Docker, and no accounts, tokens or settings:

```bash
docker compose up    # http://localhost:5176
```

The first start copies the list of holds from Hugging Face and can take a few minutes. Voting works without logging in.
A development copy can never write to the public dataset.

The website reloads by itself. After changing Go code, run `docker compose restart hub-backend`.
`docker compose down -v` stops everything and deletes your local database.

To work on the login, copy `.env.example` to `.env` and follow
[Creating the OAuth apps](docs/deployment.md#creating-the-oauth-apps). To become a maintainer of your own copy, put
your Hugging Face user ID in `MAINTAINERS`.

### Check it

| Part | Command | Needs |
| --- | --- | --- |
| Website | `cd frontend && npm ci && npm run check` | Node.js 22 |
| Backend | See [Tests](backend/README.md#tests) | Go, Docker, golangci-lint |
| Containers | `scripts/check-production-stack.sh` | Docker |

The same checks run on every pull request.

### Open the pull request

- Start from `main` and open the pull request to `main`.
- One topic per pull request. Say what changes for the people using the website, and how you tested it.
- Change the documentation in the same pull request when something in it is no longer true.
- Never commit secrets. Everything starting with `VITE_` ends up in the public website.
- Never change a database migration that is already on `main`, add a new one.

Your code is published under the [MIT license](LICENSE).

## Report a security problem

Not in a public issue, please: see [SECURITY.md](SECURITY.md).
Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).
