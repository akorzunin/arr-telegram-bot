# ARR Telegram bot (standalone Go)

Private-chat long-polling bot for Radarr and Sonarr; no third-party Go modules or public webhook. This repository is independent of the Ansible repository. CI publishes `ghcr.io/akorzunin/arr-telegram-bot:latest`; the ARR Ansible repository runs that image in its existing Compose stack. **Do not run alongside the Python bot with the same Telegram token** (competing getUpdates consumers). No deployment is performed by this repo.

## Contract

Requires these variables (normally `/srv/deploy/arr/bot.env`):

| Variable | Purpose |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | Telegram bot token |
| `TELEGRAM_ALLOWED_USERS` | Comma-separated Telegram numeric user IDs; empty preserves Python behavior and allows any private chat |
| `TELEGRAM_CLEANUP_USERS` | Comma-separated IDs allowed to permanently delete media; defaults to `TELEGRAM_ALLOWED_USERS`, and deletion is disabled if both are empty. Does not restrict download requests or `/list`. |
| `RADARR_API_KEY`, `SONARR_API_KEY` | ARR API credentials |
| `RADARR_QUALITY_PROFILE_ID`, `SONARR_QUALITY_PROFILE_ID` | Positive numeric default/original-preferred profile IDs |
| `RADARR_RU_PROFILE_ID`, `SONARR_RU_PROFILE_ID` | Russian-required quality profiles; enable together with all Bazarr settings below |
| `BAZARR_URL`, `BAZARR_API_KEY` | Bazarr connection (e.g. `http://bazarr:6767`); optional language feature, all settings required together |
| `BAZARR_EN_PROFILE_ID`, `BAZARR_RU_PROFILE_ID` | Bazarr English/Russian subtitle profile IDs |
| `RADARR_URL`, `SONARR_URL` | Internal ARR URLs (compose overrides to `http://radarr:7878`, `http://sonarr:8989`) |
| `RADARR_ROOT`, `SONARR_ROOT` | Root folder paths inside ARR |
| `TRANSMISSION_URL` | RPC endpoint for file-preserving cancellation; defaults to `http://host.docker.internal:9092/transmission/rpc` |

The ARR Compose stack sets internal Radarr/Sonarr URLs, media roots, and the workstation proxy at `host.docker.internal:20171` for Telegram; it bypasses the proxy for the two ARR names. The container runs as the ARR deployment user and mounts `/srv/deploy/arr/config/bot:/state` writable. The existing `/state/offset` is retained. `/state/notifications.json` holds imported-event checkpoints, request/chat mapping and delivery dedupe. Mount it persistently and back it up; it contains chat IDs and titles, not credentials. The process logs generic errors only, never URLs or response bodies containing secrets.

Build/test: `go test ./... && go vet ./...`; optional real-GPU check: `ARR_TEST_NVENC=1 go test -run TestWorkerRealFFmpeg -v ./...`. FFmpeg integration tests skip when the binaries are unavailable. CI also publishes `:worker` and `:worker-SHA` from `Dockerfile.worker`. The bot remains a small scratch image; the worker image includes Ubuntu FFmpeg and uses the host NVIDIA driver through NVIDIA Container Toolkit.

Build: `CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o arr-telegram-bot .`. Publishing from `master` is handled by `.github/workflows/image.yml`. There are no ports to expose. A private GHCR package may require `docker login ghcr.io` with read:packages on the target host.

## Behavior

Send a plain title to search both apps, `/movie TITLE`, or `/series TITLE S02` (also `season 2`). At most five results per app; select, then confirm within 15 minutes. A series defaults to season 1. A new movie searches immediately. A confirmed re-request of an existing movie with no file and no active/pending ARR queue entry re-enables monitoring and runs `MoviesSearch`, preserving its profile and path. With language support disabled, movies with files or active queue entries are left unchanged. With language support enabled, downloaded titles enter the confirmed language-management flow; active downloads are not duplicated. A new series monitors only the requested season; an existing series monitors the requested season and its episodes, and queues `SeasonSearch`. The bot checks history `downloadFolderImported` events; it sends a chat notification only for tracked request IDs and requested episode selections. For a new series, the episode's season is checked via Sonarr before notifying. A startup history high-water mark prevents old imports from being attributed to later requests. An unsuccessful Telegram send leaves the checkpoint behind for a later retry (successful sends can still duplicate if the process crashes between Telegram acceptance and durable checkpoint). An update offset is written before handling each update, as in the Python bot: crashes can drop an unhandled request but cannot replay an add.

If an initial download search has no active or pending release after five minutes
and the request is still missing files, the bot sends a **Provide magnet link**
button for that request. The timeout does not cancel the search or disable
monitoring. The timer and notification state survive restarts; requests saved
before this feature are not timed retroactively.

### Buttons and item IDs

`/start` or `/menu` opens a persistent keyboard: **My requests**, **Downloads**,
**Languages**, **Library**, **Search**, and **Help**. My requests includes completed
items, newest first, with pagination. Choose an item for audio/subtitles, manual
magnet submission, preparation retry, or cancellation; destructive actions still
require confirmation. These item buttons survive bot restarts.

`/item 11` (or simply `11`) opens bot request #11. `/language 11` and `/cleanup 11`
use the same stable, chat-scoped request IDs, not Radarr/Sonarr IDs. For ARR titles
without a bot request, use `/language movie:7` or `/language series:2 S02` (also
supported by `/cleanup`). Numeric IDs never fall back to title substring matching.

### Manual magnets

Use **My requests → item → Provide magnet link**, then paste the link, or send
`/set 11 magnet:?xt=urn:btih:…`. Confirm the displayed target and torrent before
anything downloads. Hex and base32 v1 info hashes are supported, with or without
`dn`. Magnet selection bypasses indexer quality/language checks; verify the content.
Existing ARR downloads and already-existing Transmission torrents are not duplicated.

The bot persists the torrent hash, tracks progress in Downloads, and imports after
completion through ARR's manual-import API using copy mode (torrent data remains
available for seeding). Manual movie torrents download under
`/downloads/incoming/manual-movies/<torrent hash>/<title> (<year>)` so Radarr can
recognize the selected movie even when the torrent filename is unparseable. The bot
only imports files Radarr accepts for the selected movie. Series files must resolve
to the selected series and season. Rejected or ambiguous files, including older
unparseable downloads, require review in ARR instead of repeated import attempts.
One manual torrent is tracked per request;
review it in ARR/Transmission before attempting another. An uncertain import
submission is not automatically replayed. The current stack shares `/downloads`
between Transmission and ARR; other mount layouts require path mapping first.

### Language profiles and extra tracks

With the optional language configuration enabled, confirmation offers **Original + EN**
(default), **Russian + RU**, and **Original + RU subs**. Original audio is a preference,
not a guarantee. The managed Russian profile requires a Russian custom-format score
of 10000; original audio adds 100 to prefer releases containing both. Release metadata
can be wrong; worker-ready notifications warn when requested Russian audio is missing
or unverified. Streaming readiness does not guarantee subtitle availability.

Use `/language REQUEST_ID`, `/language TITLE`, or `/language TITLE S02`.
Undownloaded titles can save a profile after confirmation without starting another
search. Downloaded titles additionally support:

- Inspect ARR's reported audio language tags; missing tags mean unknown, not absence.
- Apply a language profile after confirmation. Missing/unverified Russian audio needs
  a separate **replacement-search confirmation**, with no profile changes before it.
- **Fetch EN/RU subtitles** searches Bazarr without changing profiles or downloading
  another video. Existing tracks/sidecars are kept. Searches can find nothing;
  check Bazarr for results. New SRTs are mirrored to tracked streaming copies.
- **Rebuild streaming audio** regenerates old single-audio optimized copies with all
  source audio tracks. Existing optimized files stay until a replacement validates.
- ARR cannot fetch standalone dubbing. A confirmed replacement search keeps current
  originals until import; it does not force a downgrade or guarantee an eligible release.
  For missing Russian audio, the bot first checks interactive search results. If ARR
  accepts nothing, an explicit RuTracker `[RUS(int), ...]` internal-audio tag can
  bypass only the managed 10000-point Russian-language minimum and equal-format-score
  rejections (a parser bug can swallow tags before the year). Quality, seeders,
  title matching, blocklists and every other rejection remain enforced. External
  dubbing, subtitle-only tags and unknown rejection messages do not qualify.
  A search with no safe candidate reports **no download**, not merely "queued".
  `/active` distinguishes download completion from ARR import and displays import
  warnings. A ready existing streaming copy does not mean a pending replacement
  has imported. If ARR cannot parse a downloaded filename (for example, no year),
  resolve its import warning instead of requesting another download.

ARR/Bazarr profiles are **whole-title settings**, including the **whole series**;
changing them can enable automatic upgrades of other monitored seasons. Extra subtitle
searches and explicit `SeasonSearch` target the selected season. The latest saved title
preference wins across requesters/seasons. Subtitle profile assignment waits for Bazarr
synchronization and retries durably; legacy requests without preferences are unchanged.
Browsing shows at most 20 matches; narrow the title to find additional entries.

### Download controls

- `/requests` lists all active (including completed) request records with item buttons.
- `/active` (alias `/downloads`) lists this private chat's saved bot requests with
  ARR queue status/progress, or a waiting/timed-out status when files are missing
  but no torrent is active. Completed requests without a queue entry
  and cancelled requests are hidden. Downloads added outside the bot are not shown.
- `/cancel NUMBER` uses the stable request number from `/active` and requires a
  user/chat-bound confirmation within 15 minutes. It disables monitoring for the
  movie or selected season and its episodes, leaving other seasons unchanged.
  It removes the torrents through Transmission RPC with `delete-local-data=false`;
  ARR clears these entries on its next download-client poll. Explicitly ignoring
  an already-removed torrent can crash Radarr's `IgnoreDownload` handler, so no
  redundant queue deletion is sent. Pending releases without torrents are removed
  from ARR's delay queue. No releases are blocklisted or searched for replacements.
  ARR's own `removeFromClient=true` would delete files and is deliberately not used.
  Torrent removal negotiates Transmission's 409 session-ID challenge. The current
  stack has RPC authentication disabled; keep that endpoint private.
- Cancellation affects the shared ARR item, including other chats requesting that
  same movie/season. Packs shared across seasons **as reported by ARR's queue**
  and rows with unknown season metadata are refused before changing monitoring.
  Contents absent from ARR's queue are not inspected; manage mixed/untracked
  season packs manually. Non-Transmission downloads are
  refused. Failures can leave monitoring disabled or some torrents removed; inspect
  ARR/Transmission and retry the request (it remains tracked until completion).
- Cancelled scopes no longer receive import notifications; cancellation survives
  restarts. Previously imported files and partial torrent data remain on disk.
  Already-running explicit ARR searches can still finish after cancellation; inspect
  ARR's queue and manage any later grabs there. To restart a cancelled, missing
  movie, search/select/confirm it again in the bot (or use Radarr monitoring/search).
  The new request is tracked for import notifications; the cancelled record stays
  cancelled. A new series request can re-enable the selected season.

Checks use mock ARR, Telegram and Transmission servers; no real downloads or live
service integration is exercised by the unit tests. Publish the updated bot image
before pulling/recreating the bot in the Ansible stack; this checkout alone does
not change a running container.

### Disk cleanup

- `/list` (or `/cleanup`) lists downloaded **ARR** movies and individual
  seasons, including titles added outside the bot. Eight per page, oldest first.
  Dates are ARR file `dateAdded` (import date, not torrent start date); a season
  uses its oldest currently imported file. Unknown dates sort last. Sizes count
  imported files once, not actual reclaimable bytes: hardlinks, open player file
  handles, torrent copies and optimized copies affect disk savings.
- `/cleanup TITLE` searches the local library by case-insensitive title substring.
  Append `S02` to select a season or `all` to select a whole series, e.g.
  `/cleanup Show S02` or `/cleanup Show all`. A named search also includes empty
  entries, so partial cleanup or orphaned optimized copies can be retried.
- Select a candidate, inspect its scope/size/torrent count, then **Delete
  permanently**. Both selection and final confirmation are private-chat/user-bound,
  expire after 15 minutes, and cannot be replayed. Permanent deletion requires
  membership in `TELEGRAM_CLEANUP_USERS` (or `TELEGRAM_ALLOWED_USERS` when cleanup
  admins are unset). Leave `TELEGRAM_ALLOWED_USERS` empty to keep download requests
  and read-only `/list` open while restricting deletion to cleanup admins.
  No admins in either list means deletion is disabled. Identity is checked again
  at final confirmation. Files/torrents are rechecked before deletion;
  changed plans require a fresh confirmation. Listing itself never deletes files.
- Cleanup disables monitoring, cancels every saved request for that shared scope
  (across chats), deletes associated Transmission torrents with
  `delete-local-data=true`, then deletes imported files through ARR. **ARR entries
  are retained** to preserve history and make failures retryable. A season leaves
  other seasons and their monitoring unchanged; whole-series cleanup also disables
  monitoring of new seasons. This is shared-library deletion, not per-user removal.
- Safety checks refuse any title with an ARR queue entry (cancel downloads first),
  episode files shared across seasons, history hashes shared with another scope,
  torrents sharing data paths, and torrents with unproven video/unknown files.
  Association uses import history hashes/paths or exact imported-file paths;
  every torrent video must be proven to belong to the selected scope. No fuzzy
  filename guesses. Mixed-season packs can only be removed as a whole series when
  every video is proven. History scans are capped at 100 pages of 100 records
  per app; reaching the cap fails closed. Transmission and ARR must use the same
  `/downloads` paths.
- With `PREPARATION_DIR` enabled, cleanup cancels matching preparation jobs and
  queues optimized-directory deletion. The **updated worker must be running**:
  it removes the selected movie/season directory, subtitle sidecars and abandoned
  staging data on its single worker thread, then refreshes Jellyfin. This avoids
  deleting alongside an encode/subtitle sync or allowing old jobs to resurrect
  copies. Receipts survive restarts; `/list` reports pending/complete cleanup.
  Re-requests of an overlapping scope are blocked until completion. No writable
  media/optimized mount or new credentials are needed on the bot. If preparation
  is disabled, confirmation explicitly warns that existing optimized copies remain.
- Untracked Transmission-only titles and unidentified duplicates are **not**
  included or guessed; use Transmission/Jellyfin for those. ARR recycle-bin files
  are not purged (the checked workstation has recycling disabled). Cleanup is
  nontransactional: failures can leave monitoring disabled or only some copies
  removed. Inspect ARR/Transmission, then repeat the named cleanup. Already-running
  explicit searches or external changes can race cleanup; inspect for later grabs.
  Keep the media/output trees service-owned; external concurrent symlink/rename
  manipulation is outside these single-host guarantees.

Publish and redeploy **both bot and worker images** before using optimized cleanup;
old workers do not process cleanup tasks. Tests use mock services and temporary
output trees; no live deletion is exercised.

## GPU access troubleshooting

`GPU access unavailable` means FFmpeg could not initialize CUDA/NVENC. Test an
encode **inside the preparation container**, not just `nvidia-smi` on the host:

```sh
docker exec arr-prepare-1 ffmpeg -v error -f lavfi -i color=size=128x128:rate=1 -t 1 -c:v h264_nvenc -f null -
```

A stale NVIDIA container/cgroup device grant can survive host device changes.
Recreate **only** the worker (`docker compose --profile prepare up -d --no-deps
--force-recreate prepare`), retest, then use Retry preparation. Do not restart the
whole Docker daemon or delete original media. FFmpeg stderr is bounded and used
only for safe error classification; private source paths are not logged or sent.
The separate image/styled-subtitle warning is informational, not the encode error.

## Automatic streaming preparation (opt-in)

Set bot `PREPARATION_DIR=/preparation` to enable; leaving it empty retains the
original behavior. Mount original media read-only at `/downloads` and share a
persistent `/preparation` directory with the worker, using the same UID/GID.
The worker runs the same binary with `--worker`, needs `JELLYFIN_URL` and an admin
`JELLYFIN_API_KEY`, and writes a separate `/optimized` media mount. It needs no
Telegram or ARR credentials. Run exactly one worker; a filesystem lock enforces
this on a single host. Do not run worker and bot on separate machines against a
network filesystem without revisiting locking/publication guarantees.

- Only tracked, non-cancelled Telegram movie/season requests are inspected. This
  includes previous saved requests when the feature is enabled, existing imported
  files requested again, and subsequent upgrades of those requested titles.
- Existing downloaded movie requests do not search again or change ARR monitoring.
- Inspection chooses **video copy/remux**, **audio-only conversion**, or **NVENC
  video encoding**. Stream-copy does not modify originals; it creates a new MP4.
- Initial target: SDR, H.264 8-bit, up to 1920×1080 without upscaling. Video encoding
  targets 12 Mbps, maxrate 14 Mbps, a 14 Mbit VBV buffer to leave burst/audio headroom. Skip encoding only when the
  source averages at most 15 Mbps and five-second packet windows stay at most
  18 Mbps (audio included). The final output is checked against the same budget.
  This is a buffered-player heuristic, not a guarantee against subsecond peaks.
- Keep **all audio tracks**, with the source default track first (otherwise the first).
  Preserve language/title tags and one default disposition. Copy compatible AAC-LC
  mono/stereo or convert each track to 192 kbps AAC stereo. Surround originals remain
  available in the original library. Very large audio track sets can exceed the
  streaming bitrate budget and fail validation; no tracks are silently discarded.
- Copy external SRT/PGS `.sup` and extract embedded SubRip/mov_text as SRT or PGS
  losslessly as `.sup` sidecars, with language, forced and default flags. MP4 cannot
  contain PGS, so Jellyfin indexes these alongside the video. Chrome needs server-side
  burn-in when PGS is selected (video transcoding); compatible clients can render it
  directly. No OCR or permanent burn-in during preparation. Other image/styled formats
  remain in originals with a warning. Later external subtitle additions/changes are
  mirrored without re-encoding; sidecars over 64 MiB are not mirrored.
  Existing ready jobs automatically backfill embedded subtitles once without replacing
  the prepared video. No ASS styling conversion or automatic HDR tone mapping; HDR is **blocked**.
- Episodes available in a season are prepared in numeric episode order, including
  multi-episode files and old queues created out of order. Unrelated titles retain
  their FIFO queue slots. Missing/unimported episodes are not waited for, and active
  encodes are not preempted when an earlier episode arrives.
- One job at a time; queue/results survive restart. Interrupted jobs restart rather
  than trying to resume a partially encoded MP4. Sources are fingerprinted using
  path/size/mtime; this assumes immutable ARR imports.
- Staging is outside `films`/`shows`; validated output replaces the final file
  atomically. Full decode and bitrate checks precede publication. Free-space checks
  reserve the output budget plus 1 GiB. An upgrade never deletes the old good video
  before a new one validates. Subtitles are staged too; the sidecar set is published
  file-by-file before index refresh, not atomically with the video. Old-version
  subtitle sidecars are removed on successful replacement. Treat optimized folders
  as worker-owned (manual subtitle edits there can be replaced). Originals/hardlinks/
  seeding files are never written.
- Jobs are deduplicated across chats, and newer versions supersede older pending
  jobs for the same output. `/cancel` retains its existing shared ARR semantics and
  also cancels preparation no active requester still needs; published copies remain.
- `/active` includes queued/checking/preparing/progress/validating/indexing/failure
  states, hiding fully downloaded and ready requests. `/retry NUMBER` or the Retry
  button retries failed/blocked preparation without downloading again. Ownership
  is checked, and a retry applies to the shared physical job.
- Ready notifications require Jellyfin indexing, not just ARR import. Season-pack
  updates are batched per poll; duplicate Telegram delivery remains possible if the
  process crashes after Telegram accepts a send but before its checkpoint is saved.
  If indexing alone failed, retry reuses the already published video.

Create Jellyfin **Streaming Films** and **Streaming Shows** libraries pointing to
`/optimized/films` and `/optimized/shows`, respectively; the paths must match the
worker's output mount. Enable user access and real-time monitoring. The worker
checks the matching library exists before encoding and refreshes/index-verifies
published video by path and indexed file size. It does not automatically create
libraries or alter users.

Back up `notifications.json` and the queue's `requests/`, `results/`, `cancel/`,
`cleanup/`, and `cleanup-done/` together. JSON state includes media paths/titles/chat IDs, not API keys. Queue files
are retained for restart/deduplication; per-tick queue scans become quadratic with
large histories, so introduce an output-key index/retention before thousands of jobs.
The worker polls every 30 seconds when idle; status discovery remains tied to
Telegram polling. Verify Direct Play and real two-client SyncPlay on target clients
before assuming all codecs/subtitles/buffering conditions are covered.

Notifications are polled after each Telegram long poll (normally 25 seconds). History reads page through up to 100 pages of 100 records; an excessive backlog results in a retry/error, not silent skipping. On first startup, ARR history must be reachable before accepting requests. The service must have permission to create files in `/state`.
