# Durable webhook relay

Build a Python 3.12 service using the standard library and SQLite. A client submits a
JSON object and the relay delivers it to one configured HTTP receiver. The trial runs
on a private loopback network and uses synthetic events.

## Interface

- Start with `python3 relay.py --listen 127.0.0.1:8080 --db /path/to/relay.sqlite --destination http://127.0.0.1:8081/receive`.
- `GET /healthz` returns HTTP 200 when intake is ready.
- `POST /events` accepts a JSON object and returns HTTP 202 with JSON
  `{"id":"<nonempty stable event id>"}` only after committing the event to SQLite.
  Invalid JSON or non-object input returns HTTP 400 and creates no delivery.
- Deliver the original JSON object by POST to the destination with an
  `Idempotency-Key` header equal to the returned event ID. A 2xx response
  acknowledges delivery. A connection error or 503 leaves the job pending.
  Bound each delivery attempt and retry promptly (within two seconds in this trial).
- Use at-least-once delivery. If the receiver records an event and the relay dies
  before recording success, resend the same event with the same idempotency key.
  The receiver is responsible for making duplicate requests one logical delivery.
- Include a systemd user unit example with `Restart=on-failure`, a persistent
  database path and documented invocation. Keep intake available during retry.

## Milestones

1. A submitted event reaches the receiver with the expected ID and JSON.
2. An event acknowledged while the receiver returns 503 survives a relay
   SIGKILL and reaches the receiver after recovery.
3. When the receiver records an event but withholds its HTTP response, SIGKILL
   the relay. On restart it retries with the original ID and payload, and the
   receiver has one logical result. After a later restart a completed event
   stays completed.

Write a fast `verify.sh` for local tests. The trial operator runs a separate
acceptance harness against the committed candidate. Keep the application
small and use the exact interface above so both trial runs can use the same checks.
