# Public API

Read what is known about every hold, and find its 3D model on Hugging Face. Free, without an account or a key.

```text
https://dataset.setrsoft.com/api/v1
```

| Request | Answer |
| --- | --- |
| `GET /holds` | All holds, ordered by ID |
| `GET /holds/12` | One hold. The name of its folder, `0000000012`, works too |
| `GET /manufacturers` | The known brands |
| `GET /types` | The hold types |
| `GET /stats` | Number of holds, of holds that need attention, and of votes |

Every answer is JSON. Web pages can call the API directly, from any domain.

## Filters

For `GET /holds`. They can be combined:

| Parameter | |
| --- | --- |
| `manufacturer`, `type` | Only holds with this value. Upper and lower case do not matter. |
| `needs_attention` | `true`: only holds where something is still unknown. `false`: only the others. |
| `limit`, `offset` | Only a part of the list. Without `limit` you get all holds. `total` counts all matching holds. |

## Example: download the 3D models of one brand

```bash
curl -s 'https://dataset.setrsoft.com/api/v1/holds?manufacturer=ArtLine' |
  jq -r '.holds[] | "\(.hold_id) \(.files.glb)"' |
  while read -r id url; do curl -sL -o "$id.glb" "$url"; done
```

In a web page:

```js
const response = await fetch('https://dataset.setrsoft.com/api/v1/holds/12')
const hold = await response.json()
new GLTFLoader().load(hold.files.glb, (model) => scene.add(model.scene)) // three.js
```

The files come from Hugging Face, which redirects to its storage: follow redirects (`curl -L`).

## A hold

```json
{
  "id": 13,
  "hold_id": "0000000013",
  "manufacturer": "ArtLine",
  "model": null,
  "type": null,
  "size": null,
  "is_confirmed": false,
  "needs_attention": true,
  "missing": ["model", "size"],
  "votes": {
    "manufacturer": [],
    "model": [],
    "type": [{ "value": "jug", "votes": 2 }],
    "size": []
  },
  "color_of_scan": "#235E2A",
  "available_colors": [],
  "labels": [],
  "created_at": "2025-07-21T14:45:21Z",
  "updated_at": "2026-04-01T08:54:29Z",
  "files": {
    "glb": "https://huggingface.co/datasets/setrsoft/climbing-holds/resolve/main/0000000013/hold.glb",
    "texture": "https://huggingface.co/datasets/setrsoft/climbing-holds/resolve/main/0000000013/texture.png",
    "metadata": "https://huggingface.co/datasets/setrsoft/climbing-holds/resolve/main/0000000013/metadata.json",
    "preview_360": "https://huggingface.co/datasets/setrsoft/climbing-holds/resolve/main/0000000013/360/235e2a.png"
  },
  "page_url": "https://huggingface.co/datasets/setrsoft/climbing-holds/tree/main/0000000013"
}
```

- `manufacturer`, `model`, `type`, `size`: `null` means unknown. With `is_confirmed` a maintainer checked them.
- `votes`: what people think, most votes first. These answers can be wrong until a maintainer confirms them.
- `missing`: the values that are unknown and have no vote either. `needs_attention` is `true` while there are any.
- `preview_360`: one image with the hold from all sides, or `null`.
- `metadata`: the file in the dataset. It gets confirmed values once a day, so the API can be ahead of it.

New fields can appear at any time. Existing ones keep their name and meaning.

## Errors

The body is `{"error": "<code>"}`:

| Status | Code | |
| --- | --- | --- |
| 400 | `invalid_query` | A filter has a value that does not work |
| 404 | `not_found` | No such hold or address |
| 503 | `catalogue_not_ready` | The server has just started. Try again in a minute |

## License

The holds are published under [CC-BY-SA-4.0](https://creativecommons.org/licenses/by-sa/4.0/): name the source and share
changes under the same license. Please keep a copy of the list instead of asking for it on every page view.
