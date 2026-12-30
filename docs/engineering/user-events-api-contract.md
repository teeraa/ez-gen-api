# Events for open pages: GET /api/v1/events

Server-sent events that tell a signed-in user's open pages what to load again. They carry no data and
replace polling; pages keep a slow poll (60 s) as a backup and go back to their normal rate when no
events arrive. Web: `src/lib/live.ts` (one stream per visible tab), `src/hooks/use-live-poll.ts`.

| event | data | meaning |
|---|---|---|
| `ready` | `{"topics":[]}` | events are arriving |
| `change` | `{"topics":["video","points"]}` | these changed; an empty list means anything may have |
| `ping` | `{"topics":[]}` | every 15 s |

Topics: `film`, `video` (images, clips, สร้างวิดีโอ, promo clips), `director`, `story`, `editor`,
`marketplace`, `points`. The tables behind each are in `apps/repositories/user_event_repository.go`;
a new job table must be added there with what a page shows of a row. Do not use `updated_at` for a table
that workers claim or check: they write it every few seconds, and every write would reload the pages.

- `id` is the version of the user's work. A browser that reconnects sends it as `Last-Event-ID` and
  gets `change` with no topics if something happened in between.
- A stream ends after 120 s (the server's write timeout is 150 s); the browser reconnects.
- At most 12 streams per user; further ones get 429 and keep polling.
- One loop per process checks all users with an open page in one query: 0.25 s after a write of this
  process (at most once a second), and every 5 s for changes made elsewhere. Nobody online, no query.
- TikTok post status is not covered: TikTok only answers when asked, so that dialog still polls.
