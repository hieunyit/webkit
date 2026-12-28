# CI scripts

- `gate.sh`: decides the `ci-gate` job. A new job in `ci.yml` must be added to the `needs` of `ci-gate` or to the `NOT_REQUIRED` list in the script.
- `check-pins.sh`: the images of CI tools (kubeconform, promtool) must be pinned as `tag@sha256` and be the same everywhere.
- `docker-images.sh` + `docker-images.txt` (action `.github/actions/docker-images`): caches the golang/postgres/redis images of `public.ecr.aws` for steps that use `docker run`; when the cache misses, it pulls with a limited number of retries. The group `dockerfile` is the base images of `deploy/Dockerfile`, read from its `FROM` lines, for jobs that build that image. When `public.ecr.aws` refuses a digest-pinned image, the same digest is pulled from `mirror.gcr.io`.
- `check-images.sh`: `docker-images.txt` must match the images used in the workflows and in `rolling-upgrade.sh`; when a digest or the Go version changes, edit both places. It also reports a job of `ci.yml` that calls `make` without using the cache action first. `ci.yml` must not use `services:` either.
- `services.sh`: starts Postgres and Redis for a job from the cached images and waits until they are ready. It replaces `services:`, whose images the runner pulls before any step, so they cannot be cached.

Tests: `bash tools/ci/gate_test.sh`, `bash tools/ci/check-pins_test.sh`, `bash tools/ci/docker-images_test.sh`.
