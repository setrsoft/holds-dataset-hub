# Architecture

The hub is moving from a static website to a website with its own backend. This page describes the goal and
marks what exists already.

## Who stores what

| Hugging Face dataset | Postgres |
| --- | --- |
| 3D files, textures and photos of published holds | Votes, voters and accounts |
| `metadata.json` of each hold, `train.jsonl` | Known brands and models, hold types |
| `votes.json` of each hold, until the old website is gone | A copy of these votes, without who made them |
| | Proposed and confirmed identifications |
| | Submissions of new holds, their progress and the next free hold ID |

The database decides what a hold is. One scheduled routine in the backend copies **confirmed** values to Hugging
Face in a single commit. Nothing else writes to the dataset, and votes are never published there. The SetRsoft app
keeps reading `train.jsonl`, so that file and the folder names must stay as they are.

## Services

```text
browser ── hub-web (nginx: website, /api/ ──► hub-backend (Go) ──► hub-db (Postgres)
   │                                                │
   └── 3D files and images ──► Hugging Face ◄───────┘ catalogue, confirmed values, accepted holds
```

- **hub-web**: React website in `frontend/`.
- **hub-backend**: Go program in `backend/` with chi, pgx and goose. It updates the database schema when it starts.
- **hub-db**: Postgres 17.

## Rules

**Voting**

- Anyone can vote on brand, model, type and size. An answer is saved as soon as it is clicked, and clicking it again
  removes it. All answers for one hold are one vote.
- Without an account, a person can vote on 5 holds. On the next hold the website asks them to log in.
- Votes made before logging in move to the account.
- A maintainer confirms the result. Votes alone never change the dataset.

- A hold needs attention while its brand, model, type or size has neither a value nor a vote. The home page starts
  with some of these holds, those with the fewest votes first. When there are none left, it starts with the holds that
  have the fewest votes.

**Public API**

- Everyone can read the holds at `/api/v1`, see [api.md](api.md). The website uses it too.
- Other people's programs depend on it: fields can be added, but not renamed or removed. For that there would be a
  `/api/v2`.
- It never contains who voted.

**Identification**

- Maintainers are the Hugging Face users listed in `MAINTAINERS`. They work on the page `/review`.
- A maintainer confirms all four values of a hold at once. Unknown is a value too, so a mistake can be taken back.
- The website shows confirmed values at once. They win over the values in the dataset.
- An answer that nobody should see can be hidden on all holds. The votes stay in the database, but are neither shown
  nor counted.

**Publishing**

- Once a day at 03:00 UTC the backend copies confirmed identifications to Hugging Face in a single
  commit, and only when something changed. `hub preview-publish` shows what would change without
  writing anything.
- It needs `HF_PUBLISH_TOKEN`; without it nothing is ever written. Votes and names of people stay in the database.
- The commit is refused when the dataset changed in the meantime. The next try, one hour later, reads everything again.
- `meta/global_index.json` is not updated: the known brands are in the database.

**Logging in**

- With Hugging Face or Google. There are no passwords of our own.
- The hub asks only for the identity, never for write access to someone's Hugging Face account.
- SetRsoft accounts can be added later as another way to log in.

**Adding holds**

- Only for people who are logged in. Files stay private until a maintainer accepts the hold.
- The hold gets its ID when it is accepted, so two holds never share one.
- A dashboard shows contributors where each of their holds is:

| Step | Meaning |
| --- | --- |
| Received | The files have arrived |
| In review | A maintainer is looking at them |
| Building the 3D model | Only for holds sent as photos |
| Waiting for you | The maintainer asked for something |
| Accepted | It has an ID and goes out with the next update |
| Published | It is in the dataset, with a link |
| Declined | With the reason |

**Privacy**

- The address of a visitor is not written to the request logs and is never published. Limits against abuse may keep
  it for a short time.
- Personal data stays in the database and is never copied to Hugging Face.

## Progress

- [x] Foundation: backend, database, containers, automated checks
- [x] Catalogue: import the holds and existing votes, and serve the holds to the website
- [x] Voting: anyone can vote on brand, model, type and size, 5 votes per visitor without an account
- [x] Login: with Hugging Face or Google, the votes move to the account
- [x] Identification: maintainers confirm what a hold is and hide abusive answers
- [x] Publishing: confirmed values go to Hugging Face once a day
- [ ] Adding holds: upload, review and contributor dashboard
- [ ] Move `dataset.setrsoft.com` from GitHub Pages to Coolify

Until the last step, the live website is the static version: it still talks to Hugging Face directly and does not use the backend.
