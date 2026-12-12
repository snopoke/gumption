# `gumption sim`: synthetic workload

`gumption sim` generates realistic task events in
[protocol v1](protocol/event-v1.md): several task types on several queues,
tenants, failures with stack traces, retries, revocations, rejections,
heartbeats and slow outliers. Use it to fill a demo project before any real
integration, to test the ingest path, and (from M1) to load-test it.

It writes NDJSON to stdout or a file, or posts it to an ingest URL the way an
SDK does.

## Quick start

```bash
# One minute of traffic (about 10 runs a second) ending now, to stdout
gumption sim

# 5 seconds at 100 runs a second into a file, reproducibly
gumption sim --out=events.ndjson --rate=100 --duration=5s --seed=42 --start=2026-12-01T09:00:00Z

# Live traffic for an hour into a running server
GUMPTION_INGEST_KEY=<ingest key> gumption sim --realtime --duration=1h \
  --url=http://localhost:8080/ingest/v1/events
```

With `--url`, the last line on stderr adds up the ingest answers:
`gumption sim: ingest accepted N, rejected M` (the [ingest API](api/ingest.md)).
Simulated events are valid, so M should be 0.

A failed attempt looks like this (one line in the output):

```json
{"v":1,"event_id":"01a230d5-1c4c-7822-9699-75549685a2d5","type":"failed",
 "ts":"2026-12-01T09:00:02.508322Z","task_id":"cc36eeb4-4260-4844-a9a9-cf2721d7debf",
 "attempt":1,"task_name":"apps.chat.tasks.send_message","queue":"chat","env":"prod",
 "worker_id":"celery@sim-worker-01:16322","duration_ms":618,
 "tags":{"channel":"whatsapp","region":"us-east-1","tenant":"acme"},
 "error":{"type":"openai.RateLimitError","message":"Rate limit reached",
  "stack":[{"filename":"celery/app/trace.py","function":"trace_task","module":"celery.app.trace",
            "lineno":453,"context_line":"R = retval = fun(*args, **kwargs)","in_app":false},
           {"filename":"apps/chat/tasks.py","function":"send_message","module":"apps.chat.tasks",
            "lineno":37,"in_app":true}]}}
```

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--out PATH` | `-` (stdout) | Write NDJSON, one event per line. Exclusive with `--url`. |
| `--url URL` | | POST gzip-compressed NDJSON batches (at most 1,000 events and 1 MB each) with `Authorization: Bearer <key>`. Any non-2xx answer stops the run with exit code 1. |
| `--key KEY` | `$GUMPTION_INGEST_KEY` | Ingest key for `--url`. |
| `--rate N` | `10` | Runs enqueued per second, on average (a Poisson process). |
| `--duration D` | `1m` | Runs are enqueued during this window (Go duration: `30s`, `2h`). |
| `--start T` | now − duration; now with `--realtime` | RFC 3339 start of the window. |
| `--realtime` | off | Send each event at its timestamp, as a live system would; buffered events are flushed at least every 2 s. Without it, every event is written at once (a backfill). |
| `--seed N` | random | Seed of the random source. The seed in use is printed on stderr. |
| `--profile FILE` | built-in | Workload profile (below). |
| `--print-profile` | | Print the profile in use as JSON and exit. |

Runs are enqueued inside the window; their later events (start, heartbeats,
retries, end) follow even when they fall after it, so every run in the output
reaches a final state: `succeeded`, `failed`, `revoked` or `rejected`.
Events are written in timestamp order. In a backfill the window ends now,
so the last runs' later events carry timestamps in the future. With `--realtime` the command runs
until the last run finishes, which can be long after `--duration` (slow
tasks, retry backoff).

**Memory.** The generator holds one attempt of each run in flight and one
pending heartbeat per attempt, so memory grows with the attempts in flight
(about `--rate` × how long an attempt stays queued and running), not with
retries, heartbeats or the length of the window. Measured peaks: a profile
whose every run fails and retries 100 times, at `--rate=1000 --duration=1m`
(18 million events), about 240 MB; the default profile at the maximum
`--rate=1000000` for 5 s (16 million events), about 2.1 GB.

**Determinism.** The same `--seed`, `--start`, `--rate`, `--duration` and
profile always produce byte-identical output, event IDs included, with the
same Go version (`math/rand/v2` does not promise its value streams across Go
releases; the toolchain is pinned in `mise.toml`). Without
`--seed` and `--start`, each run differs; copy the seed from stderr to repeat
one.

## Workload profile

The built-in profile is a small web app: a `chat` queue, a `default` queue
and a slow `reports` queue, six task types, five tenants. Start a custom
profile from it:

```bash
gumption sim --print-profile > profile.json
# edit profile.json
gumption sim --profile=profile.json --duration=10m
```

A minimal profile:

```json
{
  "env": "staging",
  "workers": 4,
  "heartbeat_ms": 30000,
  "tenants": ["acme", "globex"],
  "tags": {"region": ["eu-west-1", "us-east-1"]},
  "task_types": [
    {
      "name": "apps.chat.tasks.send_message",
      "queue": "chat",
      "weight": 3,
      "duration": {"median_ms": 180, "p95_ms": 900},
      "wait": {"median_ms": 40, "p95_ms": 400},
      "failure_rate": 0.05,
      "retry_rate": 0.8,
      "max_retries": 3,
      "slow_rate": 0.01,
      "slow_factor": 25,
      "errors": [{"type": "httpx.ReadTimeout", "message": "timed out"}],
      "tags": {"channel": ["web", "slack"]}
    },
    {
      "name": "apps.reports.tasks.generate_report",
      "queue": "reports",
      "weight": 1,
      "duration": {"median_ms": 45000, "p95_ms": 240000},
      "wait": {"median_ms": 2000, "p95_ms": 30000},
      "revoke_rate": 0.02
    }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `env` | `env` of every event; omit for none. |
| `workers` | Worker processes (`worker_id` values), 1 to 10,000. |
| `heartbeat_ms` | Heartbeat interval of a running task; `0` for none, else at least 1000. |
| `tenants` | Values of the `tenant` tag. The first is the busiest: tenant *i* gets weight 1/*i*. |
| `tags` | Extra tags on every run: key → the values, picked uniformly per run. |
| `task_types[].name`, `queue` | `task_name` and `queue` of its events. |
| `weight` | Share of runs, relative to the other task types. |
| `duration`, `wait` | Log-normal distributions of run time and of the time between `enqueued` and `started`, given by median and p95 in milliseconds. |
| `failure_rate` | Probability that an attempt raises an error. |
| `retry_rate`, `max_retries` | Probability that a failing attempt is retried (`retried`, then a new attempt with backoff of about 1 s, doubling per attempt, at most 10 minutes), up to `max_retries` times. Otherwise it ends `failed`. |
| `revoke_rate` | Probability that an attempt is revoked while still queued (which ends the run). |
| `reject_rate` | Probability that a worker rejects an attempt as soon as it starts. |
| `slow_rate`, `slow_factor` | Probability that an attempt takes `slow_factor` (1 to 1000) times longer: the slow outliers. |
| `errors` | Exceptions a failure raises, picked uniformly; `RuntimeError` when empty. Stacks have Celery's tracer frame and the in-app task function; the fingerprint is left to the server. |
| `tags` | Extra tags on this task type's runs. |

Unknown fields are an error, and every value is checked against the protocol's
limits, so a profile that loads produces only valid events.

## Implementation

`cmd/gumption/sim` (generator, profile, sinks) and `cmd/gumption/sim.go`
(flags). The tests check every output line against
[`schema/event.v1.json`](../schema/event.v1.json) and
`domain.ParseEvent`, and that every run merges into a final state
(`domain.MergeEvents`).
