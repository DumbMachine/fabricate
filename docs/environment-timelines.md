# Environment timelines

A scenario is a frozen snapshot. A timeline makes the world move: a file of
dated events that `fab timeline apply` sends to a running environment, one
simulated day at a time. Day 0 is the seeded state; day N is the Nth day after
it. Use it to test whether an agent can own an outcome over a working week.

Every event is an ordinary provider API call against one of the environment's
services, made as one of that service's identities. Nothing reaches into
storage. If the world needs to change in a way the provider has no API for,
use the provider's real mechanism (for a bounce, insert a mailer-daemon message
into Gmail), not a backdoor.

## Declare it

In the environment manifest, name the file relative to the manifest:

```yaml
apiVersion: fabricate.dev/v1alpha1
kind: Environment
metadata: {name: my-env}
timeline: my-env.timeline.yaml
services:
  gmail: {resource: gmail, scenario: gmail.nextdim-sales.v1}
  slack: {resource: slack, scenario: slack.nextdim-workspace.v1}
```

For an official environment (embedded in `fab`), the timeline file lives
beside the manifest in `environments/` and is named `<env>.timeline.yaml`.

## Format

```yaml
apiVersion: fabricate.dev/v1alpha1
kind: Timeline
events:
  - id: d1-0710-inbound-lakeview     # unique, stable: ^[a-z0-9][a-z0-9._-]{0,63}$
    day: 1                           # integer >= 1
    at: "07:10"                      # 24-hour HH:MM; orders events within a day
    service: gmail                   # a service name in the environment
    as: owner                        # optional identity, see below
    request:
      method: POST                   # GET, POST, PUT, PATCH or DELETE
      path: /gmail/v1/users/me/messages   # the provider path, no query string
      query: {internalDateSource: dateHeader}
      body:
        labelIds: [INBOX, UNREAD]
        raw: !base64url |            # fab base64url-encodes the text (CRLF line ends)
          From: Name <name@example.example>
          To: Maya Rao <maya@nextdim.io>
          Subject: New demo request
          Date: Mon, 30 Nov 2026 07:10:00 -0500

          Message body.
    note: One line saying what this event means in the story.
```

Rules checked by `fab environment validate` (and `timeline list`/`apply`):

- `id` is unique; `day >= 1`; `at` is a valid `HH:MM`; `note` is required.
- `service` names a service in the environment.
- `as` is an identity the service can honor (below). Unknown fields fail.
- `path` starts with `/` and carries no query (use `query`; a list value
  repeats the key).

Events on one day apply in `at` order; ties keep file order. `at` is
informative: it orders events, it does not delay them.

### Identities (`as`)

- omitted or `owner`: the service's own token (for the NextDim Slack that is
  Maya, for Gmail the one mailbox).
- a bare name, for resources that accept per-identity credentials
  (`httpresource.Descriptor.IdentityTokenPrefixes`): the first prefix plus the
  name, so `daniel` on Slack is `xoxp-fab-daniel`.
- a full sandbox identity token starting with one of the prefixes
  (`xoxb-fab-crm-bot`).

A resource without identity prefixes (Gmail, Calendar, HubSpot) only has its
owner; any other `as` fails validation. A name the provider does not know fails
the event with the provider's own error (`invalid_auth` on Slack).

## Commands

```sh
fab timeline list <environment-or-manifest>            # day, at, id, service, note
fab timeline apply <environment-or-manifest> --day N   # send day N to the live run
```

`apply` finds the live run by environment name: while `fab run` is up it writes
`run.json` (service URLs and the run's random tokens, mode 0600) into the run's
request-log directory (`$FAB_LOG_DIR` or `<config>/fab/logs/<env>/<run id>/`)
and removes it on exit. The newest run whose process is alive is used; pass
`--run <run id>` to pick another. No ports to pass.

Applied events are recorded in `timeline-applied.json` in the same run
directory, keyed by event id. Applying a day again sends nothing and reports
`already_applied` with the original ids. The first failing event stops the
day (later events report `not_run`); failed events are not recorded, so a retry
resumes there. The command exits non-zero after printing the results.

JSON output (`-o json`, the default when piped):

```json
{
  "environment": "nextdim-gtm",
  "runId": "20261127T140853.211706000Z-a21e6f9b",
  "day": 1,
  "events": [
    {
      "id": "d1-0710-inbound-lakeview",
      "day": 1, "at": "07:10", "service": "gmail",
      "method": "POST", "path": "/gmail/v1/users/me/messages",
      "status": "applied",
      "httpStatus": 200,
      "created": {"id": "fab-gmail-message-...-000001", "threadId": "fab-gmail-message-...-000001"},
      "appliedAt": "2026-11-27T14:09:02.7Z",
      "note": "Real inbound demo request ..."
    }
  ]
}
```

`status` is `applied`, `already_applied`, `failed` or `not_run`. `created`
carries the identifiers the provider answered with (`id`, `threadId`, `ts`,
`channel`, `message.ts`, and `results.id` for batch answers) so a scorer can
match them against world state. `error` is set on failure. A response with
HTTP status >= 400, or a JSON body with `"ok": false` (Slack), is a failure.

`list -o json` returns `[{day, at, id, service, as, note}]` in application order.

## Limits

- Timelines apply to `fab run` environments. Sandboxes started from the
  console (`fab serve`) are not registered.
- Message dates come from what the event sends: Gmail `messages.insert` with
  `internalDateSource=dateHeader` carries the Date header; Slack `ts` values
  and ids on created rows use the process clock.
