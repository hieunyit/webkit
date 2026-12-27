# Security policy

**English** · [Tiếng Việt](SECURITY.vi.md)

## Reporting a vulnerability

**Do not** describe a vulnerability in a public issue, pull request or discussion.

Use GitHub's private reporting on this repository: the **Security** tab → **Report a vulnerability**, or
[open the form directly](https://github.com/hieunyit/webkit/security/advisories/new). Only you and the maintainers can read the report.

If you do not see the **Report a vulnerability** button (the feature is not enabled yet), open an issue only to ask for a private contact channel.
Do not put technical details, reproduction steps or exploit code in that issue.

A good report contains:

- the commit or branch you tested and the affected component;
- the smallest set of steps that reproduces the problem, with the relevant configuration;
- the impact you observed (which data can be read, which permission is bypassed);
- a suggested fix, if you have one.

Do not send real secrets, real personal data or database dumps. Test only against your own installation.

## Supported versions

Only the latest 1.x release is supported. Security fixes go to `master` and ship in the next `1.x.y` patch release; there are no maintenance branches
for older versions. To receive a fix, update to the latest 1.x release.

## Response time

There is no commitment yet on response time or on when a fix is released.

## Scope

In scope: the code in `go/`, `cmd/`, `web/packages/`, `deploy/`, `tools/`, `plugins/inventory`, and the code
`create-webkit-app` generates.

Out of scope:

- fixtures that are insecure on purpose for tests (`plugins/_evil`, `plugins/_e2edep`), which are not part of the build;
- the sample credentials in `docker-compose.yml`, which are for development only;
- a plugin that runs in the same process and gets around static analysis: a plugin is trusted code, **not a
  sandbox** (see the [trust model](docs/en/guides/plugin-isolation.md#trust-model-read-this-first)). Vulnerabilities in the
  layers of defence (database roles, `core_api`, egress, `webkit-plugin check`) are in scope.

## Reporting a vulnerability in a deployed application

A webkit server publishes `/.well-known/security.txt` for reports to **the team that operates that application**. The operator sets
the contact address with `app.security_contact`; when it is empty the server uses `mailto:security@<host of app.base_url>`, so
set the value or make sure that mailbox exists. Report vulnerabilities in the framework itself as described at the top of this page.

## Related documents

- [docs/SECURITY-REVIEW.md](docs/SECURITY-REVIEW.md) (Vietnamese): review results and the status of each finding
- [docs/en/runbook.md](docs/en/runbook.md#5-security-incidents): handling incidents in operation
