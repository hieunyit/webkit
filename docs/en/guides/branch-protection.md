# Branch protection for `master`

Source configuration: [`.github/branch-protection.json`](../../../.github/branch-protection.json). This file is **not applied automatically**: the repository owner runs the command below (it needs admin rights on the repository).

## Default decisions

- One required check: `ci-gate`. This job needs 15 jobs: lint, actionlint, api-breaking, core-api-compat, rolling-upgrade, test-go, plugins, plugin-scaffold, test-web, test-contract, e2e-real, security-scan, contract-fuzz, build-image (Trivy scan), dast (ZAP baseline). The logic is in `tools/ci/gate.sh`.
- Changes must go through a PR, with 0 approvals (`required_approving_review_count: 0`; code-owner review is off because CODEOWNERS has one person). `required_conversation_resolution: true`, no force-push, no branch deletion.
- `enforce_admins: false` at first, so the owner has a way out. Record every bypass in `docs/DECISIONS.md`. Setting it to `true` is the owner's own decision, once `ci-gate` has proved stable.
- `strict: false` (no rebase onto the latest master before merging). Linear history is off because the repository uses merge commits.
- `changesets` and `perf-smoke` are not in `ci-gate`. A failing Trivy (`build-image`) or ZAP (`dast`) blocks the merge. When the registry reports `Data limit exceeded` or 429, rerun the failed job (`gh run rerun <run> --failed`). The golang/postgres/redis images of `ci.yml` are cached (`.github/actions/docker-images`; the databases are started by `tools/ci/services.sh` instead of `services:`); the images of `docker build` and of the nightly perf workflow are not, so this error can still happen there.
- `ci-gate` fails when a job it needs is failure, cancelled or skipped. The only exception: `api-breaking` and `core-api-compat` (which only run on `pull_request`) may be skipped on other events.
- Apply this JSON only **after** the `ci-gate` job is on master. An open PR needs a new CI run (a push, or close and reopen) before the `ci-gate` check appears.

## Apply

```bash
# 1. Read the real check names from a recent green run (compare with contexts in the JSON)
gh api repos/hieunyit/webkit/commits/<sha>/check-runs --jq '.check_runs[].name' | sort
jq -r '.required_status_checks.contexts[]' .github/branch-protection.json | sort

# 2. Apply
gh api -X PUT repos/hieunyit/webkit/branches/master/protection --input .github/branch-protection.json

# 3. Check the running configuration (GET fields also have url/enabled, so compare the core part)
gh api repos/hieunyit/webkit/branches/master/protection \
  --jq '{contexts: .required_status_checks.contexts, enforce_admins: .enforce_admins.enabled,
         approvals: .required_pull_request_reviews.required_approving_review_count,
         force_push: .allow_force_pushes.enabled}'
```

If the API returns 403 "Upgrade to GitHub Pro", nothing is enforced on the server; `ci-gate` is then only a check to look at before merging.

## Rollback

```bash
# Remove all protection (immediate, touches no data)
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection

# Remove only a check stuck at "Expected" (the job was renamed): edit contexts in the JSON and PUT again,
# or temporarily delete just the status checks:
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection/required_status_checks
```

## Adding, renaming or removing a job

- Changing a job's `name:` (except `ci-gate`) does not affect branch protection, because the only required check is `ci-gate`.
- When you add a job or change a job **key** in `ci.yml`, update `needs` of `ci-gate` (written on one line), or add the job to `NOT_REQUIRED` in `tools/ci/gate_test.sh` if it is meant not to block merging. The `actionlint` job runs `bash tools/ci/gate_test.sh` and fails if a job is in neither list.
- A required job with an `if:` may only use the condition `github.event_name == 'pull_request'` and must be in `PR_ONLY` of `tools/ci/gate.sh`.
- Do not rename `ci-gate`. If you must, apply branch protection again (step 2) right after the merge, or every PR hangs at "Expected".

## `concurrency`

`cancel-in-progress` in `ci.yml` is on only for `pull_request`; a run for a push to master is not cancelled by the next push, so every master commit has its full check status.
