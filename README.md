# Climbing Holds Dataset Hub

[![CI](https://github.com/setrsoft/holds-dataset-hub/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/setrsoft/holds-dataset-hub/actions/workflows/ci.yml)

Website to browse the open dataset of 3D-scanned climbing holds
[`setrsoft/climbing-holds`](https://huggingface.co/datasets/setrsoft/climbing-holds) and to contribute to it.

Live at [dataset.setrsoft.com](https://dataset.setrsoft.com/).

## What it does

- Lists the holds with search, filters and a 3D view.
- Shows which holds still need a manufacturer, model or type.
- Lets everyone vote on what a hold is.
- Lets people logged in with Hugging Face propose a new hold.
- Lets people without an account send a new hold.
- Offers the data of all holds to other programs: [docs/api.md](docs/api.md).

## How it works

- The website (React) and its backend (Go with Postgres) run on our own server. The database holds votes, accounts and
  what maintainers confirmed.
- The files of the holds and their published details are in the dataset on Hugging Face. The backend reads them every
  10 minutes, and can copy confirmed details back once a day.
- Adding a hold does not use the backend yet. With a Hugging Face login it becomes a pull request on the `staging`
  branch of the dataset. Without one, it goes to a separate program,
  [climbing-holds-dataset-indexer](https://github.com/setrsoft/climbing-holds-dataset-indexer), which stores it in a
  private Hugging Face repository for review. That program also rebuilds `train.jsonl` and `meta/global_index.json`.

[docs/architecture.md](docs/architecture.md) has the details and what is planned.

## Development

With Docker, everything at once:

```bash
docker compose up    # http://localhost:5176
```

Or only the website, with Node.js 22:

```bash
cd frontend
npm install
npm run dev          # http://localhost:5173
npm run check        # lint and production build
```

The website's settings are optional and explained in [`frontend/.env.example`](frontend/.env.example).

```text
frontend/    # website: React, TypeScript, Vite, Tailwind CSS
backend/     # API: Go and Postgres, see backend/README.md
docs/        # architecture and deployment
scripts/     # check of the production containers
```

Every pull request is checked by [`ci.yml`](.github/workflows/ci.yml): lint, build, tests, known vulnerabilities and
a start of the production containers.

## Contributing

Everyone can help, with holds or with code: [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems as described
in [SECURITY.md](SECURITY.md).

## Deployment

See [docs/deployment.md](docs/deployment.md).

## License

The code is under the [MIT license](LICENSE). The dataset has its own license, CC-BY-SA-4.0.
