---
name: tier0-uns-sample-subscriptions
description: "Subscribe to collection Sample changes over SSE, including direct and managed subscriptions."
---

# Sample realtime subscriptions

Use this reference when a task needs live Sample values from a UNS
collection rather than a current-topic snapshot or historical query.

## Requirements

- The target collection must allow realtime streaming:
  `samplePolicy.realtimeStream.enabled = true`.
- The API key must be bound to the workspace that owns the collection and have
  `uns.read`.
- A subscription expires after the server-defined lifetime. Treat a
  `reset` event with `STREAM_EXPIRED` as terminal and create another stream if
  the user still needs it.

## Direct SSE subscription

For a one-off consumer, subscribe directly with a collection ID and one or more
record IDs. This needs no managed subscription object:

```bash
tier0 uns subscribe \
  --collection-id <collection-id> \
  --record-id <record-id> \
  --freshness-ms 120000 \
  --count 1 --timeout 30s --json
```

`--record-id` is repeatable. Add `--no-snapshot` to skip the initial snapshot
frame. `--json` emits NDJSON, one SSE event per line; use `--format pretty` or
`--format raw` for interactive output.

## Managed subscriptions

Use managed subscriptions when the set of records should be shared or changed
without rebuilding the URL on every connection.

1. Create an empty subscription and note its `subscriptionId` and `version`:

   ```bash
   tier0 uns sample-subscriptions create --json
   ```

2. Register one collection and one or more records using the current version:

   ```bash
   tier0 uns sample-subscriptions register \
     --subscription-id <subscription-id> \
     --collection-id <collection-id> \
     --record-id <record-id> \
     --expected-version 1 --json
   ```

3. Connect with the subscription ID:

   ```bash
   tier0 uns subscribe \
     --subscription-id <subscription-id> \
     --count 1 --timeout 30s --json
   ```

4. Read or change the current definition:

   ```bash
   tier0 uns sample-subscriptions get --subscription-id <subscription-id> --json
   tier0 uns sample-subscriptions unregister \
     --subscription-id <subscription-id> \
     --collection-id <collection-id> \
     --record-id <record-id> \
     --expected-version 2 --json
   tier0 uns sample-subscriptions delete --subscription-id <subscription-id> --dry-run --json
   # after user confirmation
   tier0 uns sample-subscriptions delete --subscription-id <subscription-id> --json
   ```

`expected-version` is optimistic concurrency control. On `VERSION_CONFLICT`,
read the subscription again and retry with the new version. Deleting or
changing a managed subscription causes active SSE streams to receive `reset`
with `SUBSCRIPTION_CHANGED` and `retryable: false`.

## SSE events

| Event | Meaning |
| --- | --- |
| `snapshot` | Current cached Sample or `state: missing`; includes `freshness` when checked |
| `change` | New Sample committed for a subscribed record |
| `heartbeat` | Keepalive emitted while no data arrives; does not count toward `--count` |
| `reset` | Stream ended; inspect `reason` and `retryable` before reconnecting |

`change` data contains `collectionId`, `recordId`, `data`, `time`,
`receivedAt`, `quality`, `freshness`, `streamEpoch`, and `sequence`.
Treat `freshness: stale` or `unknown` as a warning, not proof that the device
is online.

## Safety and automation

- Always bound agent runs with `--count` or `--timeout`.
- Use `--dry-run --json` before register, unregister, or delete when explaining
  changes to a user.
- Do not repeatedly reconnect after a non-retryable `reset`; fix authorization,
  subscription changes, or expiry first.
- Do not use this stream as a substitute for historical queries or MQTT when
  the workspace uses MQTT for continuous UNS topic delivery.
