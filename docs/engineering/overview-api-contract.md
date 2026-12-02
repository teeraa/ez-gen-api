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

## GET /overview/points?range=

Point-usage chart: net points (charges minus refunds) each generation menu spent, per period.
`range`: `day` (14 days, default) · `month` (12 months) · `year` (5 years). Unknown values fall back to `day`.
Periods are bucketed in the display timezone (`APP_TIMEZONE`, default Asia/Bangkok) and zero-filled;
a period whose refunds outweigh its charges is clamped to 0, so bars and totals never go negative.

```json
{ "range": "day", "total": 2426,
  "buckets": [ { "start": "2026-11-19T00:00:00+07:00", "label": "19 พ.ย.", "image": 30, "video": 120, "film": 0, "voice": 12 } ],
  "byMenu": [ { "key": "video", "points": 1642 } ] }
```

`buckets` is oldest-first and ends in the current period. `label` is the short Thai axis label.
`byMenu` lists all four menus sorted by points descending (the first is the most-used).

Menus pool the three point ledgers: `film` = `film_point_entries`; `video` = `director_point_entries`
plus `ai_point_entries` features `video_job`/`story_video`/editor/chat; `image` = `image_job`/`story_image`/`marketplace_ai`;
`voice` = `voice`/`editor_voice`; `story_analysis` counts as `film`.

## GET /overview/failed?limit=

Most recent unfinished work across menus, newest first, for the dashboard's failed-work modal.
`limit` 1–50 (default 50). Voice has none (a voice row is stored only when it succeeds).

```json
{ "items": [ { "id": "…", "menu": "image|video|film", "title": "…", "reason": "…", "href": "/studio/images", "createdAt": "…" } ] }
```

Buckets mirror the dashboard counts: image/film = failed+cancelled, video = failed+needs_attention.
`title` is the prompt (image/video) or series name (film). `href` opens the menu the work was made in.

`reason` is always a human Thai line, never empty and never internal error text: the stored failure
message when there is one, else the failure code mapped to Thai, else the job's step and status
(film reads from its `kind`, e.g. "การสร้างวิดีโอช็อตไม่สำเร็จ", since a failed film's detail lives
in the episode document, not the job row).

## GET /overview/library?kind=&q=&page=&limit=

`kind`: `film_character` · `film_video` (exports + finished shot clips) · `voice` · `product`.
`limit` 1–50 (default 20). `q` filters by name/text (≤ 200 characters). Unknown kind → 422 `VALIDATION_ERROR`.

```json
{ "items": [ OverviewItem ], "total": 31, "page": 1, "limit": 20 }
```

`OverviewItem`: `id, kind (image|video|film_video|film_clip|film_character|voice|product), title, subtitle,
mediaType (image|video|audio|""), url, expiresAt, seconds, href (studio page it was made in), createdAt`.

The library's own assets (character, video, prop) stay on `GET /assets`.
