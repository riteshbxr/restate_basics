# restate-basics

A learning project demonstrating [Restate](https://restate.dev) durable workflows in Go.

Models the same email open-tracking flow as `temporal_basics` — wait, send an email, wait for the recipient to open it (via a signal), then branch — so the two projects can be compared directly.

## What it does

`EmailWorkflow` interprets a step graph defined in `config.json` and executes each step durably:

1. **wait** — durable sleep (`restate.Sleep`)
2. **sendEmail** — sends an email via `EmailService.Send` (2s simulated delay, journaled via `restate.Run`)
3. **waitForEvent** — blocks on a workflow promise with a configurable timeout (`restate.WaitFirst`)
4. **Branch:**
   - Signal received → `sendEmail` with "Thanks for opening!" body
   - Timed out → `sendEmail` with "We missed you" body

## How Restate differs from Temporal

| | Temporal | Restate |
|---|---|---|
| **Model** | Pull — workers poll task queues | Push — Restate calls your HTTP server |
| **"Worker"** | Separate long-running process | Your service IS the handler |
| **Storage** | External DB (Cassandra / PostgreSQL) | Embedded (RocksDB) — one container |
| **Protocol** | Temporal gRPC SDK | Plain HTTP — any client can trigger or signal |
| **Signals** | `GetSignalChannel` + `ReceiveWithTimeout` | Workflow Promise + `restate.WaitFirst` |
| **Activities** | Registered on worker, polled | Durable service calls (`restate.Service[T].Request`) |
| **Side effects** | Activity body | `restate.Run` block inside any handler |
| **Workflow ID** | Assigned by server, returned to caller | Chosen by caller, used as URL path segment |
| **Infrastructure** | Cassandra + OpenSearch + Temporal server | Just Restate server |

## Project structure

```
restate-basics/
├── config.json                        # Step graph + contact data
├── workflow/
│   └── types.go                       # WorkflowInput, Step, ContactInfo (shared types)
├── service/
│   ├── main.go                        # Restate HTTP server — registers both handlers
│   ├── email_workflow.go              # EmailWorkflow — Run + SignalEmailOpen handlers
│   └── email_activity.go             # EmailService — Send handler (activity equivalent)
├── trigger/
│   └── main.go                        # CLI: start a workflow (blocking until done)
├── signaler/
│   └── main.go                        # CLI: send a signal (resolve the email-open promise)
├── api/
│   └── main.go                        # HTTP REST API (non-blocking trigger + signal + status)
├── Dockerfile                         # golang:latest base, no CMD (set via compose)
├── docker-compose.yml                 # Pre-built image: restate + service + registrar + api
└── docker-compose-dev.yml             # Same but builds from local source
```

## Prerequisites

- Go 1.24+
- Docker + Docker Compose

## Quick start

```bash
docker compose up -d
```

Services started:

| Service | Port | Purpose |
|---|---|---|
| Restate ingress | `8080` | Trigger workflows and send signals |
| Restate admin UI | `9070` | Inspect services, invocations, state |
| Go service | `9080` | Your handlers (Restate calls this) |
| REST API | `8081` | HTTP API for triggering workflows |

> **Note:** The `registrar` one-shot container runs after Restate and the service are healthy, then calls `POST /deployments` to tell Restate where the service lives. This is Restate's equivalent of Temporal's worker registration — but it only happens once, not on every restart.

## Environment variables

| Variable | Service | Default | Purpose |
|---|---|---|---|
| `PORT` | service | `9080` | Port the Go service listens on |
| `RESTATE_INGRESS` | api | `http://localhost:8080` | Restate HTTP ingress address |

## Running services locally (outside Docker)

**Step 1 — Start Restate:**
```bash
docker compose up -d restate
```
Admin UI: http://localhost:9070

**Step 2 — Start the service** (keep running in Terminal 1):
```bash
go run ./service/
```
Listens on `:9080`. Restate will call into this.

**Step 3 — Register the service with Restate** (once, after step 2 is up):
```bash
curl -X POST http://localhost:9070/deployments \
  -H 'Content-Type: application/json' \
  -d '{"uri":"http://localhost:9080"}'
```

**Step 4 — Start the API** (keep running in Terminal 2):
```bash
go run api/main.go
# Listens on :8081
```

**Step 5 — Trigger a workflow run** (Terminal 3):
```bash
go run trigger/main.go
```
Output:
```
Starting workflow: ID=email-track-workflow-<uuid>
```
The trigger blocks waiting for the result (uses Restate's `/attach` semantics via a plain blocking POST). The workflow will sleep, send the initial email, then wait for the `email-open` promise.

## API endpoints

The API (`api/main.go`) listens on `:8081`.

| Method | Path | Body | Response | Description |
|---|---|---|---|---|
| `POST` | `/workflows` | `WorkflowInput` JSON | `202 {"workflow_id":"…"}` | Start a workflow (non-blocking) |
| `GET` | `/workflows/{id}` | — | `200 {"status":"running"\|"completed","result":"…"}` | Poll workflow status |
| `POST` | `/workflows/{id}/signal` | `{"payload":"…"}` | `200 {"ok":true}` | Send signal (resolve promise) |

## Postman collection

Import `proto/Restate_poc.postman_collection.json` into Postman to get three ready-to-run requests:

| Request | Method | URL | Description |
|---|---|---|---|
| **Trigger** | `POST` | `http://localhost:8081/workflows` | Start a workflow; saves `workflow_id` as a collection variable automatically |
| **Send Signal** | `POST` | `http://localhost:8081/workflows/{{workflow_id}}/signal` | Resolve the `email-open` promise (simulates recipient opening the email) |
| **Fetch Info** | `GET` | `http://localhost:8081/workflows/{{workflow_id}}` | Poll workflow status (`running` / `completed`) and result |

The **Trigger** request includes a test script that validates the `202` response and stores `workflow_id` in a collection variable — so **Send Signal** and **Fetch Info** work immediately after without copy-pasting the ID.

**Suggested flow:**
1. Run **Trigger** → workflow starts, `workflow_id` is saved
2. Run **Fetch Info** → status is `running`
3. Run **Send Signal** → resolves the email-open promise
4. Run **Fetch Info** again → status is `completed` with the full step log

To test the timeout branch instead, skip step 3 and wait for the `waitForEvent` timeout to fire.

## Triggering directly via Restate ingress (no API needed)

Restate's ingress is plain HTTP — any client can call it directly:

```bash
# Start a workflow (blocking — waits for result)
curl -X POST http://localhost:8080/EmailWorkflow/my-run-1/Run \
  -H 'Content-Type: application/json' \
  -d @config.json

# Start a workflow (non-blocking — returns immediately with invocation ID)
curl -X POST http://localhost:8080/EmailWorkflow/my-run-1/Run/send \
  -H 'Content-Type: application/json' \
  -d @config.json

# Send a signal
curl -X POST http://localhost:8080/EmailWorkflow/my-run-1/SignalEmailOpen \
  -H 'Content-Type: application/json' \
  -d '"user clicked the link"'

# Poll for result (non-blocking)
curl http://localhost:8080/restate/workflow/EmailWorkflow/my-run-1/output

# Wait for result (blocking)
curl http://localhost:8080/restate/workflow/EmailWorkflow/my-run-1/attach
```

## Testing both branches

### Branch A — Signal received (email opened)

While the workflow is paused on the promise, send the signal:

```bash
go run signaler/main.go "email-track-workflow-<uuid>"
```

Expected result printed by the trigger:
```
[step 0 wait] waited for 30s
[step 1 sendEmail] email sent to user@example.com — subject: "Hello from Restate" — ...
[step 2 waitForEvent] received signal email-open: user clicked the link
[step 3 sendEmail] email sent to user@example.com — subject: "Thanks for opening!" — ...
```

### Branch B — Timeout (email not opened)

Don't send a signal. After the configured timeout the workflow takes the `on_timeout` path.

Expected result:
```
[step 0 wait] waited for 30s
[step 1 sendEmail] email sent to user@example.com — subject: "Hello from Restate" — ...
[step 2 waitForEvent] timed out waiting for email-open
[step 4 sendEmail] email sent to user@example.com — subject: "We missed you" — ...
```

To test the timeout branch quickly, set `"timeout": "10s"` on the `waitForEvent` step in `config.json`.

## Key concepts

| Concept | Description |
|---|---|
| **Durable execution** | Every step is journaled — on restart Restate replays the journal, skipping completed steps |
| **`restate.Sleep`** | Durable timer — survives service restarts with no goroutine needed |
| **`restate.Run`** | Checkpoint for non-deterministic side effects (I/O, random, sleep) — result journaled, skipped on replay |
| **`restate.Service[T].Request`** | Durable service-to-service call — equivalent of Temporal's `ExecuteActivity` |
| **Workflow Promise** | `restate.Promise[T](ctx, name)` — blocks until a shared handler resolves it; equivalent of Temporal's signal channel |
| **`restate.WaitFirst`** | Races multiple futures (promise, timer) — returns whichever resolves first; enables the timeout branch |
| **Shared handler** | A workflow method with `WorkflowSharedContext` — can be called concurrently while `Run` is blocked |
| **Deployment registration** | One-time `POST /deployments` tells Restate where your service lives; Restate discovers all handlers via `/discover` |

## Deploy Docker image

```bash
export version="1.0.0"
docker build . -t riteshbxr/restate-poc:$version
docker tag riteshbxr/restate-poc:$version riteshbxr/restate-poc:latest
docker push riteshbxr/restate-poc:latest
docker push riteshbxr/restate-poc:$version
```
