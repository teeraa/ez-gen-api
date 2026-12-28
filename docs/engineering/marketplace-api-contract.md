# Marketplace API contract (manual phase)

All routes are under `/api/v1/marketplace` (user JWT). Responses use the standard envelope
`{ "data": ..., "requestId": ... }`; errors use `{ "code", "message", "requestId", "details?" }`.
Every resource is scoped to the authenticated user; another user's id answers `404 NOT_FOUND`.

This phase calls no TikTok Shop, Shopee or Lazada API. Channel fields are public storefront or
listing URLs typed by the user, posts are logged after the user publishes by hand, and sales are
entered or imported by the user. Money is sent as a number in baht and stored in satang.

| Method | Path | Body / query | Result |
|---|---|---|---|
| GET | `/shops` | `q`, `page`, `limit` | `{ items: Shop[], total, page, limit }` |
| POST | `/shops` | ShopBody | Shop (201) |
| GET | `/shops/:id` | | Shop, with `trends` |
| PUT | `/shops/:id` | ShopBody (full replace) | Shop |
| DELETE | `/shops/:id` | | 204; also removes the shop's products |
| POST | `/shops/:id/trends` | | Trends (AI, rate limited) |
| GET | `/shops/:id/products` | `q`, `status`, `page`, `limit` | `{ items: Product[], ... }` with 30-day `recentUnits`, `recentRevenue`, `contentCount`; only the cover image is signed |
| POST | `/shops/:id/products` | ProductBody | Product (201) |
| GET | `/products/:id` | | Product, with all images, `shopName`, `suggestion` |
| PUT | `/products/:id` | ProductBody (full replace) | Product |
| DELETE | `/products/:id` | | 204 |
| POST | `/products/:id/suggestions` | | Suggestion (AI, rate limited) |
| GET / POST | `/products/:id/contents` | ContentBody | `{ items: Content[] }` / Content (201) |
| DELETE | `/contents/:id` | | 204 |
| GET | `/promo-options` | | PromoOptions (styles, limits, point prices, `available`) |
| POST | `/products/:id/promo-script` | `{ style, durationSeconds? }` | `{ scene, voiceover, ai }` (AI, rate limited) |
| POST | `/products/:id/promo-check` | `{ scene, voiceover, voice? }` | `{ hits[], blocked, ownVoice }` (free, no AI) |
| POST | `/products/:id/promo-clips` | PromoClipBody | Content with `clip` (201) |
| POST | `/contents/:id/finalize` | `{ idempotencyKey }` | Content with `clip` (draft clip re-rendered at 1080p) |
| GET / POST | `/products/:id/publishes` | PublishBody | `{ items: Publish[] }` / Publish (201) |
| DELETE | `/publishes/:id` | | 204 |
| GET | `/products/:id/sales` | `days` (7-365, default 30) | `{ days, from, to, total, byPlatform[], rows[] }` |
| POST | `/products/:id/sales` | `{ rows: SaleRow[] }` (1-400) | 204; upserts by (platform, date) |
| DELETE | `/sales/:id` | | 204 |

Field shapes are the DTOs in `apps/dto/dto_open_api/marketplace_dto.go` and the requests in
`apps/requests/request_open_api/marketplace_requests.go`; the web mirror is `src/lib/marketplace-api.ts`.

Notes:

- Images: `logoUploadId` and `imageUploadIds` are ids from `POST /api/v1/uploads`. The storage key is
  copied onto the shop/product, so pictures outlive the 24-hour upload row. An id already attached is
  kept without a new lookup. Image URLs in responses are signed for one hour.
- Links (`website`, `*Url`, `postUrl`) must be http(s); a value without a scheme gets `https://`.
- Dates (`postedOn`, sale `date`) are `YYYY-MM-DD` calendar days in Thai time, not later than tomorrow.
- Content `refType` is `director_series` or `film_series` with `refId`, or both omitted. Promo clips use
  `video_job` (set by the server only); their `clip` carries the job's live status, progress and video URL.
- Promo clips: 1-6 photos in reference order (`imageIds` from the product, then `uploadIds` attached for
  this clip only), sent to Seedance 2.5 (`violet-realism`) as reference images with the product treatment
  (no synthetic image step). Styles `showcase|ugc_review|problem_solution|unboxing|lifestyle`; ratio
  `9:16|1:1|16:9`; 5-30 s; `scene` ≤ 2000, `voiceover` ≤ 300 (spoken by an off-screen Thai narrator).
  `draft: true` renders 480p and costs the draft price; finalize refines it at 1080p. Both are
  idempotent on `idempotencyKey`. Codes: `VIDEO_UNAVAILABLE` (503), `RATE_LIMITED` (429, too many active
  videos), `INSUFFICIENT_POINTS`, `DRAFT_EXPIRED` (409), `CONFLICT` (409, not a finished draft).
  A promo script costs one AI suggestion; without a text model it returns a template (`ai: false`, free).
- Another take ("เจนใหม่"): a new `promo-clips` request with the settings of an existing `clip`. `clip.imageIds` lists the
  product photos it used (absent on older clips); photos attached with `uploadIds` are not listed.
- Promo voice-over: `voice` (a Voice-menu voice, required whenever `voiceover` is set: `422 VOICE_REQUIRED`)
  speaks it once with seed-audio (one voice charge, refunded on failure) and that exact take is the voice in the
  clip; the video model never speaks the words. Narrator: mixed over the clip's own sound. Person on screen: the
  take, placed on a clip-long track, is reference audio 1 for the lips, and it replaces the clip's own sound.
  Voice errors: `VOICE_REJECTED`, `VOICE_UNAVAILABLE`, `VOICE_FAILED`.
- Speaker: `speaker` `narrator` (off-screen, default) or `actor` (the person on screen talks to the camera,
  lip-synced; only with `actor: human`). The voice note given to seed-audio follows the speaker.
- Risky-claim rules (`apps/services/promorules`, adapted from the AI clip handoff's `rules-th.json`):
  absolute/superlative claims, health and beauty claims, before/after, false urgency, unproven numbers and
  fake first-person reviews. `must` hits block `promo-clips` with `422 RULE_MUST` (details = hits); `warn`
  hits are shown only. First-person rules are skipped when the voice is the user's own recorded voice
  (`kind: reference`); numbers that appear in the product fields are facts. Spoken-only rules (first
  person, urgency) are not applied to the shot list. The promo script returns its own `hits`.
- Voice gender: the video model follows the picture and Thai polite particles over the voice sample, so
  the chosen voice's gender (preset description, or the words on the user's own voice) must agree:
  `voice-particle` (ค่ะ with a male voice, ครับ with a female one) and `voice-speaker` (`speaker: actor`
  with an `actorDescription` of the other gender) are must hits; the prompt names the speaker's gender.
  `promo-check` takes `speaker`, `actor`, `actorDescription` too and returns `voiceGender`.
- The voice-over is measured after it is spoken (ffprobe). A line longer than `durationSeconds - 0.8` s fails with 422 `VOICE_TOO_LONG` (`details: { seconds, limit }`, voice points refunded). Otherwise, for a person on screen, the prompt names when the speech starts and ends so the lips move only then.
- Real use: `actor` `human|animal` (omit for product only) plus `actorDescription` (≤ 200) asks for at
  least one shot of the target buyer using the product (shoes on feet, a pet using a pet product). The
  promo script suggests both.
- AI routes use the Director story planner's text model, cost no points, and are limited to
  6 requests per user per minute. Codes: `AI_NOT_CONFIGURED` (503), `AI_FAILED` (502), `RATE_LIMITED` (429).
  Trends come from the model's general knowledge, not live marketplace data.
- Limits: 50 shops per user, 500 products per shop, 6 images per product, 100 contents and
  200 publishes per product (`409 MARKETPLACE_LIMIT_REACHED`).

## Affiliate mode (migration 053)

Follows the affiliate-creator knowledge doc's manual-import phase: the creator is the publisher, the
merchant is the seller, and every value here is typed in by the user (`sourceType: manual_import`),
so the UI marks it as unverified. No affiliate or social API is called; nothing is appended to links.

- A shop has `kind`: `seller` (default, the user's own store) or `affiliate` (an affiliate channel).
  `kind` is read on create only and never changes.
- Products of an affiliate shop require `affiliatePlatform` (`tiktok_shop|shopee|lazada`, where the
  merchant sells it) and, on create, `affiliateUrl` (+ optional `affiliateLinkLabel`), which becomes
  the first affiliate link. They take `productUrl`, `sourceShop` (≤ 120, the merchant),
  `commissionRate` (0–100 % as the user was told; `null` = unknown, stored as basis points) and
  `termsNote` (≤ 1000, the program's promotion terms; AI scripts and captions must follow it).
  `stock`/`sku` are always 0/''. `priceCheckedAt` moves whenever the price changes. Products of a
  seller shop never keep these fields. The product read returns `shopKind`, `sourceType` and, for
  affiliate products, `links`.
- Affiliate links are their own records: `GET|POST /products/:id/links` (`{ platform, url, label? }`,
  up to 20 per product), `DELETE /links/:id`. Seller products have none (`422`).
- A publish takes `linkId` (a link of the same product) so results trace back to the link.
- `POST /products/:id/post-caption` `{ platform, contentId? }` →
  `{ platform, caption, hashtags[], disclosure, full, checklist[], hits[], ai }`. `full` is what to
  paste: caption, hashtags and the disclosure lines, which the server always adds (affiliate-link
  disclosure for affiliate shops, an AI-made clip tag for every caption) and never cuts.
  `checklist` is what to switch on while posting; it never claims a post is shoppable. Charges one
  text suggestion when a text model is configured; without one it returns a template (`ai: false`,
  free). AI limiter applies.
- Affiliate copy that speaks for the store (`ร้านเรา`, `ทักแชท` ...) gets a `warn` hit
  `affiliate-store-voice` in `post-caption`, `promo-script` and `promo-check`.

## Send to TikTok (Content Posting API, inbox drafts)

Off unless `TIKTOK_CLIENT_KEY`, `TIKTOK_CLIENT_SECRET` and `TIKTOK_REDIRECT_URL` are set (the
redirect must be registered on the TikTok app). Scopes requested: `user.info.basic`, `video.upload`.
Tokens are stored AES-GCM encrypted in `tiktok_accounts` (key derived from `JWT_SECRET`;
rotating `JWT_SECRET` means users reconnect). Migration `055_tiktok_accounts.sql`.

| Method | Path | Notes |
|---|---|---|
| GET | `/marketplace/tiktok/account` | `{configured, connected, displayName, avatarUrl, scopes, canDraft, needsReconnect}` |
| POST | `/marketplace/tiktok/connect` | `{url}`: TikTok authorization page; state is signed, bound to the user, 10 min |
| POST | `/marketplace/tiktok/callback` | body `{code, state}` from the redirect page; returns the account |
| DELETE | `/marketplace/tiktok/account` | revokes (best effort) and deletes tokens; 204 |
| POST | `/marketplace/contents/:id/tiktok` | 202 `TikTokPost`; sends a finished promo clip to the creator's inbox in the background |
| GET | `/marketplace/contents/:id/tiktok` | latest 5 sends of the clip, newest first (the newest is refreshed from TikTok) |
| GET | `/marketplace/tiktok/posts/:id` | one send; refreshed from TikTok while `state` is `sending` |

`TikTokPost.state`: `sending` → `inbox` (waiting in the TikTok app inbox; the creator edits the
caption, adds the product link and posts) → `posted`, or `failed` with `failReason`.
Errors: `TIKTOK_UNAVAILABLE` 503, `TIKTOK_NOT_CONNECTED` / `TIKTOK_RECONNECT` / `TIKTOK_SCOPE_MISSING` /
`CLIP_NOT_READY` / `TIKTOK_BUSY` 409, `TIKTOK_STATE_INVALID` 400, `TIKTOK_FAILED` 502.

### Direct Post (scope `video.publish`, migration `056_tiktok_direct_post.sql`)

| Method | Path | Notes |
|---|---|---|
| GET | `/marketplace/tiktok/creator` | fresh creator_info: `{nickname, username, avatarUrl, privacyLevelOptions, commentDisabled, duetDisabled, stitchDisabled, maxVideoSeconds}` |
| POST | `/marketplace/contents/:id/tiktok` | body `{mode:"direct", title, privacyLevel, allowComment, allowDuet, allowStitch, brandOrganic, brandContent}`; no body or `mode:"inbox"` sends a draft |

The API re-reads creator_info before posting and refuses a privacy level TikTok did not offer, branded
content set to SELF_ONLY, or a clip longer than `maxVideoSeconds`. Interactions are off unless allowed
and not disabled by the creator. `is_aigc` is always true. Unaudited apps: SELF_ONLY only, private
accounts only, at most 5 posting users per 24 h. Errors: `TIKTOK_PUBLISH_SCOPE_MISSING` / `TIKTOK_POST_LIMIT` 409,
`TIKTOK_PRIVACY_INVALID` / `TIKTOK_BRANDED_PRIVATE` / `TIKTOK_VIDEO_TOO_LONG` / `TIKTOK_TITLE_TOO_LONG` 422.
