# Climbing Holds Dataset Hub

[![CI](https://github.com/setrsoft/holds-dataset-hub/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/setrsoft/holds-dataset-hub/actions/workflows/ci.yml)

Website to browse the open dataset of 3D-scanned climbing holds
[`setrsoft/climbing-holds`](https://huggingface.co/datasets/setrsoft/climbing-holds) and to contribute to it.

Live at [dataset.setrsoft.com](https://dataset.setrsoft.com/).

## What it does

- Lists the holds with search, filters and a 3D view.
- Shows which holds still need a manufacturer, model or type.
- Lets people logged in with Hugging Face propose a new hold, a better 3D file or better hold details.
- Lets people without an account send a new hold.
- Offers the data of all holds to other programs: [docs/api.md](docs/api.md).

## How it works

The website is a static React app that talks to Hugging Face directly:

- It reads `train.jsonl` and `meta/global_index.json` from the `main` branch of the dataset.
- Contributions from logged-in people become pull requests on the `staging` branch of the dataset, opened with the contributor's
  own Hugging Face account. New files go into `pending/<random id>/`. A maintainer reviews them and moves
  accepted work to `main` by hand.
- Holds sent without an account go to a separate program,
  [climbing-holds-dataset-indexer](https://github.com/setrsoft/climbing-holds-dataset-indexer), which stores them in a
  private Hugging Face repository for review.
- The same program rebuilds `train.jsonl` and `meta/global_index.json`.

A backend with a database is being built to replace most of this. It is not live yet:
[docs/architecture.md](docs/architecture.md) shows the goal and the progress.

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
