# Deployment

Push to `master` and watch `.github/workflows/image.yml`. After tests pass and
both images publish, the `deploy` job sends the same commit SHA to the workstation
using its restricted SSH deploy key. It pulls the matching immutable images:

- `ghcr.io/akorzunin/arr-telegram-bot:COMMIT_SHA`
- `ghcr.io/akorzunin/arr-telegram-bot:worker-COMMIT_SHA`

The rollout updates only the running bot and preparation worker, not the ARR apps.
It leaves a stopped worker stopped and stores the successful SHA as `ARR_BOT_VERSION`
in `/srv/deploy/arr/.env`, so later Ansible runs keep using that release. There is
no per-release `compose.yaml` change. With no SHA pin, Compose falls back to
`:master` and `:worker-master`, which CI publishes after both SHA tags. The fallback
tags move independently; CI deploys by SHA so the two services stay matched.
A local Compose override that selects other images prevents the automatic rollout.

One-time setup lives in `../ansible-playbooks/playbooks/arr/deploy-bot-ci.yaml`.
The GitHub `workstation` environment allows deployments from `master` only and
contains `ARR_DEPLOY_HOST`, `ARR_DEPLOY_PORT`, `ARR_DEPLOY_USER`, `ARR_DEPLOY_KEY`,
and `ARR_DEPLOY_KNOWN_HOSTS` secrets. Pin the workstation's verified SSH host key;
never populate `known_hosts` from an unverified key in CI. Publishing to GHCR uses
Actions' own `GITHUB_TOKEN`, not the workstation SSH credentials.

To roll back, run this on the workstation as the ARR deployment user, substituting
a previously published full commit SHA:

```sh
SSH_ORIGINAL_COMMAND=PREVIOUS_COMMIT_SHA /usr/local/bin/arr-bot-deploy
```

The next deployment from `master` replaces that pin again.

## Episode ordering and PGS subtitles

The bot queues imported episodes in numeric order; the worker also repairs ordering
for existing queues, retaining FIFO slots across unrelated titles. Running jobs are
not interrupted for newly imported earlier episodes.

PGS is extracted with FFmpeg stream-copy into language-tagged `.sup` sidecars beside
the MP4, including forced/default flags. No OCR or new runtime dependency is used.
Chrome requires Jellyfin subtitle burn-in/transcoding when PGS is selected. Existing
ready jobs automatically extract/index missing embedded subtitles without replacing
their published videos; no rebuild or download is needed. After release, verify
`.sup` sidecars and external PGS streams in Jellyfin's media info for an already
prepared episode. Unsupported image/styled codecs still remain in originals.

Automatic deployment can interrupt an active encode or validation. Wait for it
to finish before pushing to `master` when you need to preserve that work. Preserve
the explicit NVIDIA device mappings in the workstation Compose file.

## GPU recovery

The Gentlemen's preparation failed because the old container returned
`CUDA_ERROR_NO_DEVICE`, while the host GPU was healthy. Recreating only the worker
restored GPU access. A synthetic encode and a short encode of the actual source
passed; the failed job was backed up and requeued without changing original media.

The temporary source snapshot and pre-deployment backups remain under
`/srv/deploy/arr/build-fixes-12cebc915b6d` and
`/srv/deploy/arr/backups/fixes-12cebc915b6d` respectively.
Do not restore notification/offset snapshots casually: doing so can replay updates
or lose tracking for requests made since deployment.
