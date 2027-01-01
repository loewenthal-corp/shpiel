# Pulling a model fast

A new GPU machine earns nothing until the weights are on it. This page sets
up Shpiel so that one command fills the machine's network link, with only
standard tools on the machine:

```bash
curl -fsSL https://shpiel.internal/api/models/org/name/pull/main | sh -s -- /models/name
```

The machine needs `curl`, `zstd` (`apt-get install -y zstd`), and the usual
coreutils and `xargs`. Then point the engine at the directory:
`vllm serve /models/name`.

## Setup

The models live in an S3-compatible bucket the GPU machines can reach:

```yaml
backends:
  models:
    type: s3
    bucket: models
    endpoint: https://<account>.r2.cloudflarestorage.com
    compression: zstd
    direct_downloads: true
```

- `compression: zstd` stores new files of 1 MiB and up compressed. Hugging
  Face clients, range requests included, still see the original files.
- `direct_downloads: true` lets the pull command fetch from the bucket
  itself. Without it, files come through Shpiel, uncompressed, and its own
  link becomes the limit.

Either can be switched at any time. Files already in the bucket keep the
form they have; delete and push a model again to convert it.

## What the command does

Shpiel answers with a shell script listing the model's files. The script
downloads up to 64 files at once, biggest first, and for each one runs
`curl | zstd -d | tee file | sha256sum`. A file gets its final name only
when its hash matches, so running the command again after a failure fetches
only what is missing. `SHPIEL_JOBS` changes the 64.

Set `HF_TOKEN` if Shpiel needs a token, and pass it to the first request
too: `curl -H "Authorization: Bearer $HF_TOKEN" ...`.

**Keep the script private.** Its bucket links work for anyone who has them,
for 6 hours, or less if Shpiel's own bucket credentials are temporary and
expire sooner. Downloads from the bucket do not show up in Shpiel's metrics
or count towards its download limit.

## What compression saves

It depends on the weights. Already-quantized ones have little left to
squeeze: DeepSeek V4.1 Flash (4-bit experts, 8-bit tables) shrinks by about
11%, estimated from a sample of its weights. Decompressing and hashing
takes a few CPU cores at 10 Gbps. On a link much faster than that, check
that the CPU keeps up.

A model Shpiel has not stored yet is fetched from upstream while the command
runs, so the first pull is not a fast one. Run it once beforehand.
