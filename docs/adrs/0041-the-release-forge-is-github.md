---
summary: The project lives on GitHub, so the release tooling speaks the GitHub API and takes its token from the environment or `gh auth token` instead of a 1Password item.
---

# 41. The release forge is GitHub

Status: Accepted
Category: Release

## Context

The project moved from Codeberg to `github.com/peterwwillis/dingles`. The
release tooling in `scripts/publish.sh` and `scripts/lib/publish-common.sh`
talks to the forge directly:

- the API root was `https://codeberg.org/api/v1/repos/<owner>/<repo>`,
- assets were uploaded as multipart form data (`-F attachment=@file`) on the
  same host,
- the credential was a Codeberg token read from a 1Password item named by
  `CODEBERG_TOKEN_OP_ITEM` in `./.env`.

None of that works against GitHub. GitHub serves the REST API from
`api.github.com`, takes asset bytes on `uploads.github.com` as the raw request
body, and the local GitHub CLI already holds a token the publisher can use.

## Decision

GitHub is the only release forge.

1. **Endpoints.** `pr_forge_init` derives `PR_API` as
   `https://api.github.com/repos/<owner>/<repo>`, `PR_UPLOAD_API` as
   `https://uploads.github.com/repos/<owner>/<repo>` and `PR_WEB` as
   `https://github.com/<owner>/<repo>` from the `origin` remote. Release create,
   release update, release lookup by tag and asset listing are
   forge-independent paths that GitHub serves unchanged.
2. **Credential resolution is ordered and never prompts.** `GITHUB_TOKEN`, then
   `GH_TOKEN` from the environment, then `gh auth token`. When all three are
   empty the publisher stops before any build and names the fix. There is no
   1Password item and `./.env` holds no secret.
3. **The token hygiene rules are unchanged.** The token is
   written to a `0600` curl config passed with `--config`, tracing is off while
   it is in scope, and it never reaches an argv, a child environment, a URL, a
   log line or an error message. The config carries the GitHub headers too
   (`Authorization: Bearer`, `Accept: application/vnd.github+json`,
   `X-GitHub-Api-Version: 2022-11-28`).
4. **Uploads are raw bodies on the uploads host,** and a refused upload (409 or
   422) is only "already there" when the release's asset list names the asset;
   anything else is an error. GitHub answers 422 for both `already_exists` and
   other validation failures, so the response code alone cannot decide it.
5. Published assets stay immutable: the publisher still downloads and hashes
   every asset rather than replacing one.

## Consequences

The present/absent/unknown rule, the read-only status contract and the
`manifest last` ordering are untouched — they were never about the forge.

The Woodpecker pipelines under `.woodpecker/` still name the Codeberg API and
registry. They are unchanged by this decision; nothing in the local release path
depends on them.
