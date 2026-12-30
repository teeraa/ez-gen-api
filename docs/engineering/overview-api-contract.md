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

## GET /overview/summary

The dashboard's first paint, in one response and without media (four parallel queries, nothing is
signed). The videos under it come from `GET /overview/videos`.

```json
{ "menus": [{ "key": "film", "total": 892, "succeeded": 790, "failed": 102, "active": 0, "extra": 0, "samples": [], "lastAt": "…" }],
  "films": [{ "id": "…", "name": "…", "episodeNumber": 2, "episodeTitle": "", "shots": ["ready", "failed", "todo"],
              "planning": false, "outline": true, "exported": false, "href": "/studio/film/…/…", "updatedAt": "…" }],
  "balance": 1767, "points": { "…": "as /overview/points?range=day" } }
```

- `menus` are in the order film, video, image, voice, marketplace; counts follow the rules of `GET /overview`.
- `films` are the 100 most recently changed episodes. `shots` is one state per shot, in film order:
  `ready`, `working`, `failed` or `todo`.

## GET /overview/videos?limit=

The newest videos the studio made, `{ "items": [OverviewItem] }`, newest first (default 9, at most 24).
Kinds: `film_video` or `film_clip` (one per episode: the joined film, else its first finished shot),
`video` (สร้างวิดีโอ) and `promo_video` (Marketplace promo clips). Product photos, characters, pictures
and voices are not videos and are left out. `posterUrl` is a still to show before the video plays.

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

## GET /overview/jobs

Background work for the navbar: what is running now and what has just ended. Polled (5 s while something
runs, 30 s otherwise), so it is one query and signs nothing.

```json
{ "items": [ { "id": "…", "menu": "film|image|video|editor", "kind": "shot_video", "title": "ชื่อเรื่อง · ตอน 1",
  "detail": "สร้างวิดีโอ ฉาก 2 · ช็อต 1", "status": "queued|running|succeeded|failed", "progress": 42, "slow": false,
  "reason": "", "href": "/studio/film/…", "startedAt": "…", "finishedAt": null } ], "active": 1, "now": "…" }
```

Nothing stays in it for long: succeeded work leaves after 10 minutes, failed after 30, and work still marked
running after 3 hours is dropped (no worker allows that long). `slow` marks work past its usual time (image 10 min,
plan 15, shot video 25, exports 30, whole series 60). Only the latest try of the same target is listed; cancelled
jobs are not. At most 30 items. Voice and sound are made inside their request, so they never appear.

## GET /overview/library?kind=&q=&page=&limit=

`kind`: `film_character` · `film_video` (exports + finished shot clips) · `voice` · `product`.
`limit` 1–50 (default 20). `q` filters by name/text (≤ 200 characters). Unknown kind → 422 `VALIDATION_ERROR`.

```json
{ "items": [ OverviewItem ], "total": 31, "page": 1, "limit": 20 }
```

`OverviewItem`: `id, kind (image|video|film_video|film_clip|film_character|voice|product), title, subtitle,
mediaType (image|video|audio|""), url, expiresAt, seconds, href (studio page it was made in), createdAt`.

The library's own assets (character, video, prop) stay on `GET /assets`.
