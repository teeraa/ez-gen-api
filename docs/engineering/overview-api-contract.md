# Overview API (dashboard + work library)

Read-only, authenticated (`/api/v1`). Every query is scoped to the signed-in user.
Media URLs are signed for one hour (`expiresAt`); an object that cannot be signed comes back with `url: null`.

## GET /overview

Dashboard counts and up to 4 recent results per creation menu.

```json
{ "menus": [
  { "key": "image|video|film|voice|marketplace", "total": 12, "succeeded": 9, "failed": 1, "active": 2, "extra": 0,
    "samples": [ OverviewItem ] } ] }
```

| key | counted rows | succeeded / failed / active |
|---|---|---|
| image | `video_generation_jobs` mode `text_image`, excluding a pipeline's character image | succeeded / failed+cancelled / the rest |
| video | `studio_pipelines` | succeeded / failed+needs_attention / the rest |
| film | `film_jobs` kinds element_image, shot_video, export | succeeded / failed+cancelled / the rest |
| voice | `voice_generations` (stored only when made) | all succeeded |
| marketplace | `marketplace_products` of live shops | active (on sale) / archived / draft; `extra` = shop count |

Film samples are exported films and finished shot clips, filled up with character images.

## GET /overview/library?kind=&q=&page=&limit=

`kind`: `film_character` · `film_video` (exports + finished shot clips) · `voice` · `product`.
`limit` 1–50 (default 20). `q` filters by name/text (≤ 200 characters). Unknown kind → 422 `VALIDATION_ERROR`.

```json
{ "items": [ OverviewItem ], "total": 31, "page": 1, "limit": 20 }
```

`OverviewItem`: `id, kind (image|video|film_video|film_clip|film_character|voice|product), title, subtitle,
mediaType (image|video|audio|""), url, expiresAt, seconds, href (studio page it was made in), createdAt`.

The library's own assets (character, video, prop) stay on `GET /assets`.
