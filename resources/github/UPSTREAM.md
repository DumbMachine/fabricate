# GitHub contract provenance

`openapi.yaml` is a curated subset of GitHub's official REST description:

- Source: [`github/rest-api-description`](https://github.com/github/rest-api-description) `descriptions/api.github.com/api.github.com.json`
- Revision: `2f8f80e47ea4d3292cf4e37ba9d9b25475e06140` (main, 2026-11-07)
- SHA-256: `b8973e498305c0e45891c45a109901f9caf6ecbf8ad0e53404a7947c503e120f`
- Declared API version: `2022-11-28`
- OpenAPI version of the upstream file: `3.0.3`

The stored contract keeps the supported operations only: the authenticated
user, rate limit, repository, branches, issues, and pull requests. Response
fields use the upstream names and types. Issue list results include pull
requests, and issue numbers and pull numbers share one sequence per
repository.
