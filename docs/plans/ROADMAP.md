# Project Heimdall Actions

## Description

Roadmap with project milestones and issues for building a Kubernetes-native CI/CD orchestration engine.

## Development Environment

- **Local Services:** Simple, localized development of individual components (API, Worker, Frontend) will rely on standard Docker containers and Docker Compose.

- **Local Cluster:** End-to-end testing and local Kubernetes development will be provisioned using `kind` (Kubernetes IN Docker).

## Project Goals

- Kubernetes-native job execution and orchestration;

- Real-time build log streaming via Server-Sent Events (SSE);

- Secure, scalable job queuing and centralized execution state management;

- Comprehensive metrics, monitoring, and alerting of the build pipelines;

- High performance and reduced database load via intelligent caching;

- End-to-end distributed tracing across API, message queue, and workers using OpenTelemetry.

## Milestone 0: Project Setup & AI-Assisted Development

Configure Claude Code as a first-class development tool for the repository by replicating the setup from an existing project.

- **Issue 0.1: Replicate Claude Code Setup:** Port the Claude Code configuration from the reference project (`CLAUDE.md`, `.claude/settings.json`, hooks, agents, skills, and MCP servers) and adapt it to this stack (Go Fiber API, Go Worker, React frontend, PostgreSQL, Redis, RabbitMQ, ClickHouse, Kubernetes) and this roadmap.

## Milestone 1: Infrastructure Core & Authentication

Establish the foundational services, database schemas, and secure access controls required to manage users and system state.

- **Issue 1.1: Keycloak OAuth Configuration:** Deploy a Keycloak instance, configure the authentication realm, and set up the OAuth 2.0 clients for both the React frontend and Go API.

- **Issue 1.2: Go Fiber API & JWT Middleware:** Initialize the Go Fiber project and implement the OAuth middleware to validate Keycloak JWT tokens and enforce route protection.

- **Issue 1.3: PostgreSQL Schema and Migrations:** Set up the Postgres database and create the initial migration scripts for the core entities (Users, Projects, Pipelines, Executions), establishing the primary data layer.

- **Issue 1.4: React Frontend Foundation:** Scaffold the React application, configure routing, and integrate the Keycloak provider for user login and session management.

- **Issue 1.5: Redis Caching Layer:** Integrate a Redis client into the Go Fiber API to cache frequently accessed data (like the image whitelist and user project permissions) to reduce load on the PostgreSQL database.

- **Issue 1.7: Review Agents:** Improve the existing reviewer agent and add two specialists: a security agent (security risks and known vulnerabilities) and a QA agent (tests and possible bugs). Each runs on a pull request's changes (the default, used in CI), on the full repository, or on a specific part of the project. (1.6 is the M1 closing task, defined in the milestone plan.)

## Milestone 2: Job Dispatching & Message Queue

Develop the API layer responsible for accepting workflow definitions, validating execution parameters, and routing them to the message broker.

- **Issue 2.0: Local RabbitMQ:** Add RabbitMQ to the Docker Compose stack (pinned image, healthcheck, named volume, `.env.example`, a required login, ports bound to `127.0.0.1`) and to the integration tests. Issue 6.1 covers only the deployment to the cluster.

- **Issue 2.1: Image Whitelist & Payload Validation:** Implement the validation logic that Issues 2.3 and 2.5 reuse for a pipeline's shell script and target image; it adds no endpoint of its own. Validate the requested image against a pre-approved list (checking the Redis cache before querying PostgreSQL). Limit the script to 64 KiB and the request body to 256 KiB, and map the shared errors to consistent 400, 403, 404, 409 and 503 responses.

- **Issue 2.2: RabbitMQ Publisher Integration:** Configure the Go RabbitMQ client within the Fiber API to establish a persistent connection and publish validated job payloads to a dedicated execution exchange/queue. Use publisher confirms, automatic reconnection, durable queues and a dead-letter queue. Define a versioned message format with a message type; a job message carries the execution UUID, image and script, and headers are allowed (Issue 6.4 uses them for trace context). `/readyz` does not check RabbitMQ: while it is down, triggered executions stay pending and Issue 2.3 sends them later.

- **Issue 2.3: Execution State Tracking:** Create the REST endpoints to trigger a saved pipeline (validating it again, because its image may have left the whitelist), generate a unique execution UUID, save the initial "Pending" state to PostgreSQL, and return the tracking ID to the frontend. Add endpoints to get one execution and to list a pipeline's executions, with pagination. Every route uses the role check of Issue 2.4, with tests for a non-member and for a viewer who tries to trigger. Record when each execution is published, and republish the ones that are still pending and have no confirmed publish after a grace period (configurable, 30 seconds by default), so that a crash between the two steps does not leave a job stuck. API replicas must not republish the same execution at the same time. Mark an execution as Failed when it is still pending after a maximum time (configurable, 24 hours by default), in case RabbitMQ loses a confirmed message. Accept an idempotency key, unique per user and pipeline, so that a trigger submitted twice creates one execution and a key never returns another user's execution. The first request gets 201; a repeated key gets 200 with the original execution, even if the pipeline changed in between. Statuses only move forward (Pending, Running, then Succeeded or Failed; Running may be skipped, so Pending to Failed is allowed) and a finished status never changes. Repeating the current status succeeds and any other change gets 409. One store query enforces this for every caller. The new columns need a new migration.

- **Issue 2.4: Project Access API:** Create the endpoints to create and list projects and to manage their members. Any authenticated user can create a project and becomes its owner; the list shows only the user's own projects. Provide a reusable role check, backed by the Redis role cache, and apply it to every project route here; Issues 2.5 and 2.3 apply it to theirs. A non-member gets 404 and a member without the needed role gets 403. Invalidate the cache when a membership changes. Viewers can only read, developers can also save pipelines and trigger and cancel executions, and owners can also manage members. A project always keeps at least one owner. Make sure the user row exists on any authenticated route, not only after a call to `/me`.

- **Issue 2.5: Pipeline API:** Create the endpoints to create, read, update and list the pipelines of a project. A pipeline holds the image and the shell script, validated as in Issue 2.1. Every route uses the role check of Issue 2.4, with tests for a non-member and for a viewer who tries to write.

- **Issue 2.6: Image Whitelist Management:** Create an endpoint that lists the allowed images for any authenticated user, and endpoints to add and remove images for the Keycloak `admin` role only. Invalidate the Redis cache on every change. Entries can be tags or digests and must match exactly. A tag can later point to other content: accept that risk for local development and recommend digests to admins.

Order: 2.0 and 2.4 depend on nothing and can run in parallel. 2.2 comes after 2.0, 2.6 after 2.4, 2.1 after 2.6 (both touch the whitelist cache), 2.5 after 2.1, and 2.3 after 2.2 and 2.5.

## Milestone 3: Kubernetes Worker Implementation

Build the standalone Go worker service responsible for consuming queued jobs and orchestrating the actual execution within the Kubernetes cluster.

- **Issue 3.1: Worker Initialization & RabbitMQ Consumer:** Bootstrap the Go worker module, connect to RabbitMQ, and implement a robust consumer with acknowledgment handling to process incoming job requests safely. Limit the retries and send messages that keep failing to the dead-letter queue from Issue 2.2. Job processing itself comes in Issue 3.3.

- **Issue 3.2: Kubernetes API Integration:** Integrate `client-go` into the worker to authenticate with the target Kubernetes cluster (using service accounts or local kubeconfig) and manage cluster resources.

- **Issue 3.3: Dynamic K8s Job Spawning:** Write the logic to translate the consumed job payload into a Kubernetes `batch/v1` Job definition, injecting the shell script as a ConfigMap or inline command into the validated container image, and submit it to the cluster. Check the image against the whitelist again before creating the Job (through the API, see Issue 3.5), set a time limit (`activeDeadlineSeconds`), and apply resource limits and a restricted security context (non-root, no privilege escalation). Do not mount a service account token into the pod (`automountServiceAccountToken: false`), because the script is untrusted. The same message can arrive more than once, so name the Job after the execution UUID, treat a Job that already exists as created, and skip an execution that already finished. Acknowledge the message only after the Job exists and the state is saved. When the image is rejected or the retries run out, mark the execution as Failed, so that it does not stay pending.

- **Issue 3.4: Execution State Sync:** Implement a watcher in the Go worker to monitor the Kubernetes Job status (Running, Succeeded, Failed) and update the central PostgreSQL database via the API. After a restart, the worker finds the existing Jobs in the cluster and continues from their current status.

- **Issue 3.5: Worker Access to the API:** Give the worker its own Keycloak service account (client credentials) and create the internal API endpoints it needs: check an image against the whitelist, read the status of an execution and update it. Updates follow the status rule of Issue 2.3. These endpoints require a Keycloak role that only the worker's service account has, instead of a project role, so users cannot call them.

- **Issue 3.6: Execution Cancellation:** Add a "Cancelled" execution status (with a new migration) and an API endpoint to cancel a pending or running execution. The worker must skip a cancelled execution that is still queued, and delete the Kubernetes Job of one that is already running. The API never talks to Kubernetes, so the request reaches the worker through RabbitMQ, as its own message type on a separate queue, so that waiting jobs do not delay it. Any worker can handle it, because the Job is named after the execution UUID; if there is no Job, there is nothing to delete. Cancelling again sends the message again, in case the first one was lost. "Cancelled" is a finished status, so add it to the store query of Issue 2.3: a late update from the worker cannot overwrite it, and a cancelled execution is never republished. The worker reads the status before creating the Job, and deletes the Job if its "Running" update is rejected because the execution was cancelled.

Order: 3.1, 3.2 and 3.5 come first. 3.3 comes after all three, 3.4 after 3.3, and 3.6 after 3.4.

## Milestone 4: Observability & Log Streaming

Implement the high-throughput logging pipeline to capture, store, and stream execution terminal outputs in real-time.

- **Issue 4.1: ClickHouse Initialization & Schema:** Set up ClickHouse and define the table schema optimized for time-series log data ingestion (e.g., execution_id, timestamp, log_line).

- **Issue 4.2: K8s Log Tailing & Persistence:** Enhance the Go worker to attach to the running Kubernetes Pod's standard output stream, batch the logs in memory, and bulk-insert them into ClickHouse efficiently.

- **Issue 4.3: Fiber SSE Endpoint Implementation:** Build an endpoint in the Go Fiber API using Server-Sent Events (SSE) that queries ClickHouse (or subscribes to an internal channel) to stream logs to the client as they are generated.

## Milestone 5: Frontend Dashboard & Real-time UI

Complete the user interface, allowing developers to manage projects, trigger builds, and monitor executions live.

- **Issue 5.1: Pipeline Management UI:** Build the React views to display and create projects, manage their members, list past executions, and provide a form to save a pipeline (selecting an image from the validated dropdown and inputting a shell script) and trigger it.

- **Issue 5.2: Live Terminal Component:** Develop a terminal-like React component that connects to the Fiber SSE endpoint, rendering the incoming log stream in real-time with auto-scrolling capabilities.

- **Issue 5.3: Execution Status Dashboard:** Implement polling or WebSockets on the frontend to reflect the real-time execution status (Pending, Running, Succeeded, Failed, Cancelled) alongside the live logs, with a button to cancel an execution that has not finished (Issue 3.6).

## Milestone 6: Infrastructure as Code & System Observability

Create the deployment configurations for the cluster and implement monitoring tools to track the health of the Heimdall Actions ecosystem.

- **Issue 6.1: Local Cluster & Service Manifests:** Define the `kind` configuration for spinning up the local cluster, and create Kubernetes manifests (or Helm charts) to deploy dependencies like Postgres, Redis, RabbitMQ, and ClickHouse. Before the first deployment outside local development, the API and the worker must refuse to start without their own settings for every service they use (database, Redis, RabbitMQ, Keycloak and ClickHouse for the API; RabbitMQ, Keycloak, the API and ClickHouse for the worker), instead of falling back to the local defaults, and must require TLS on every connection to those services.

- **Issue 6.2: Prometheus Instrumentation:** Deploy Prometheus into the cluster. Instrument both the Go API and Go Worker with Prometheus clients to expose metrics like queue depth, API latency, cache hit ratios, and job execution times.

- **Issue 6.3: Grafana Dashboards:** Deploy Grafana and connect it to Prometheus (for metrics) and ClickHouse (for logs). Build comprehensive dashboards to visualize Heimdall Actions' system health and active runner metrics.

- **Issue 6.4: OpenTelemetry Instrumentation:** Instrument the React frontend, Go Fiber API, and Go Worker with OpenTelemetry SDKs to automatically propagate context and trace requests from the initial user click, through the message broker, down to the Kubernetes job execution.

- **Issue 6.5: Distributed Tracing Backend:** Deploy an OpenTelemetry-compatible backend (such as Jaeger or Grafana Tempo) to the local `kind` cluster to collect, store, and visualize the distributed traces, integrating it into the Grafana UI.

- **Issue 6.6: API Rate Limits:** Limit the requests per user on the API, with a stricter limit on triggering executions, before the first deployment outside local development. Keep the counters in Redis so that the limits hold across API replicas, and answer 429 with `Retry-After`.

Order: 6.1 comes first, 6.2 and 6.4 after it, 6.3 after 6.2, and 6.5 after 6.3 and 6.4. 6.6 depends on nothing in this milestone. The first deployment outside local development waits for 6.1 and 6.6.
