# Runs and merge rules

A **task event** is one immutable fact about one attempt of one task
(`docs/protocol/event-v1.md`). A **run** is the state of that attempt,
identified by `(task_id, attempt)` within a project. Gumption builds runs by
merging their events. Events may arrive late, out of order, or more than
once, so the merge must give the same run whatever the order, grouping or
number of copies. That is the system's most important invariant
(`docs/design.md` → Run lifecycle).

The rules live in `internal/domain` (`run.go`: `RunFromEvent`, `Merge`,
`MergeEvents`). The ClickHouse `task_runs` table will apply the same rules
with `min`, `max` and `argMax` columns.

## States

| Event type | Run state | Lifecycle rank |
| --- | --- | --- |
| `enqueued` | `enqueued` | 1 |
| `started`, `heartbeat` | `started` | 2 |
| `succeeded`, `failed`, `retried`, `revoked`, `rejected` | the same name | 3 (terminal) |

`stale` and `lost` are **derived**: computed from time and worker heartbeats,
never sent. No event type maps to them, the protocol rejects them as event
types, and no merge produces them.

## Rules

| Run field | Rule |
| --- | --- |
| `state` | From the event with the highest lifecycle rank; equal ranks go to the later `ts`, then the greater `event_id`. |
| `duration_ms`, `error` | From the event that set `state`, so a failed run carries its own exception. |
| `enqueued_at` | Earliest `ts` of an `enqueued` event. |
| `started_at` | Earliest `ts` of a `started` event. A heartbeat does not set it. |
| `finished_at` | Latest `ts` of a terminal event. Set exactly when `state` is terminal. |
| `last_heartbeat_at` | Latest `ts` of a `heartbeat` event. |
| `task_name`, `queue`, `env`, `tags` | From the earliest event that carries them (the producer's view). Tags come from one event, never a union, so a run keeps at most 32 tag keys. |
| `worker_id` | From the latest event that names one. |

"Earliest" and "latest" order events by `ts`, then by `event_id`. Timestamps
compare as instants (any offset), and event IDs ignore letter case.

## Duplicates

Every rule is a minimum or maximum over a total order, so merging an event a
second time changes nothing: duplicates collapse on `event_id`. If a buggy
sender reuses an `event_id` for an event with different content, the merge
still gives one deterministic answer: when two values tie on `ts` and
`event_id`, the greater value wins. An `event_id` reused with a different
`ts` counts as two events: an `enqueued` event sent at 10:00:05 and again,
with the same ID, at 10:00:01 gives `enqueued_at` 10:00:01.

## How it is tested

`internal/domain/run_property_test.go` generates random event sets from
small pools of runs, timestamps and event IDs, so ties, repeated IDs and
out-of-order arrival are common, and checks with `testing/quick` (fixed seed)
that `Merge` is commutative, associative and idempotent (also for a reused
`event_id` whose events differ in any one field), that the zero run is
its identity, that shuffling and duplicating events changes nothing, that
merging partial runs equals merging all events, and that each field follows
the table above.

Retries: `retried` ends its attempt; the next attempt is a different run
(`attempt` + 1) with its own events.
