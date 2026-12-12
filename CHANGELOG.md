# Changelog

## Unreleased (`feat/live-chatting`)

Changes compared with `main`. The branch adds sending, reading and live delivery of chat messages.

### Added

- **Sending messages** over the WebSocket: each text frame on `/ws/connect` is saved to the chat.
- **Live delivery:** a saved message is sent to every connection in the chat, including the sender's.
- **`GET /chat/{chatID}?user_id=…`** returns a chat's messages, oldest first.
- **`ChatService.SendMessage` and `ChatService.GetChat`** gRPC methods. Messages are stored in a `messages` array on the chat document.
- **Membership checks:** only members of a chat can send to it, read it or connect to it.
- **Request IDs:** every chat RPC requires `meta.request_id`, created by the API. `CreateChat` and `SendMessage` store it with a hash of the payload in the `requests` collection for 24 hours. A repeat gets the cached response; the same ID with a different payload is rejected.
- **Retries:** the API tries a call up to 5 times with exponential backoff, reusing the request ID and body, when the chat service is unreachable, does not answer within 2 seconds or is still processing an earlier attempt.
- **Rate limits:** 100 requests per minute per user for each gRPC method, and 100 per minute per client IP at the API.
- **CORS:** only origins in `ALLOWED_ORIGINS` (default `http://localhost:3000,http://localhost:5173`) or the API's own origin are accepted, for HTTP and WebSocket.
- **Health checks:** gRPC health service on the chat service, and `GET /health/ready` on the API.

### Changed

- **`/ws/connect` now requires `userId` as well as `chatId`.** Missing or invalid values are rejected before the upgrade, as are non-members (`404`).
- **WebSocket events:** the server sends `{"type":"message","message":{…}}` to the chat, or `{"type":"error","error":"…"}` to the sender alone.
- **`POST /create/chat`** returns `201` with `chat_id` and `request_id`. It requires `Content-Type: application/json` and a body of at most 16 KiB. A chat can have at most 100 members.
- **The chat service listens on `127.0.0.1:8082`** by default instead of all interfaces. Set `CHAT_ADDR` to change it. `API_ADDR`, `MONGO_URI` and `MONGO_DB` are also configurable.
- **WebSocket message size** is limited to 4096 bytes. A larger message closes the connection.
- **Chat schema:** `created_by` is declared as `objectId`, and `messages` entries are validated.

### Upgrading

- Restart both the API and chat services.
- A database created from the earlier migration keeps its old validator, so message fields are not checked. Update it with `collMod`, or re-run the migration. The down migration deletes all data.

### Known issues

- **No authentication.** The server trusts the `user_id` or `userId` sent by the caller, so the membership checks can be bypassed by anyone who knows a member's ID.
- **Rate limits are held in memory,** so each instance counts separately.
- **A client that resends an HTTP request gets a new request ID,** so it can create a second chat or message. Only the API's own retries are deduplicated.
- **Traffic between the API and chat service is not encrypted.**
- **Live delivery works with one API instance only,** because connections are held in memory.
- **Chat history is not paginated.** Reading a chat, and connecting to one, loads every message. All messages share one document, which MongoDB limits to 16 MB.
- The issues listed below for deployment files, `POST /invite` and the committed Go archive still apply.

## `feat/invite-service` (merged)

Changes compared with `main`. The branch moves the project from a single PostgreSQL-backed game API to an API gateway plus a gRPC chat service backed by MongoDB.

### Added

- **Chat service** (`services/chat`): gRPC server on `:8082` with server reflection, split into handler, service and repository layers.
  - `ChatService.CreateChat` stores a chat in the `onemrps.chats` collection, made up of the creator and the invited users. Duplicate members are removed.
  - Malformed IDs and empty invite lists return `InvalidArgument`.
- **API gateway** (`services/api`): HTTP server on `:8080`.
  - `GET /health`
  - `POST /create/chat`, which takes `user_id` and `invited_user_ids` and calls the chat service with a 5 second timeout.
  - `GET /ws/connect?chatId=…`, a WebSocket endpoint that currently only logs the messages it receives.
- **Protobuf contract** in `proto/chat.proto`, with generated Go code in `shared/proto/chat`. `proto/user.proto` is a placeholder.
- **`Makefile`** with a `make protoc <name>` target.
- **MongoDB migrations** defining the `users`, `chats`, `invites` and `pending_invites` collections, with validators and indexes.
- **Shared JSON request decoder** in `shared/json`.

### Changed

- **Database:** MongoDB 8 replaces PostgreSQL 17 in the root `docker-compose.yaml`. The port is bound to `127.0.0.1` only.
- **Module path:** renamed from `github.com/Mildsauce9/1MRPS` to `1MRPS`.
- **Go version:** raised from 1.25.3 to 1.26.0.
- **Dependencies:** added the MongoDB driver, gRPC, Protobuf and Gorilla WebSocket. Removed `pgx` and `godotenv`.
- **Layout:** deployment files moved from `infra/` to `infra/dev/`, and `env` and `json` helpers moved under `services/api/internal/`.

### Removed

- The original API entry point (`cmd/`) and games handler (`internal/games/`).
- PostgreSQL SQL migrations and generated `sqlc` code.

### Known issues

- **Deployment files are out of date.** The Dockerfile still builds the removed `cmd/` and `internal/` directories with Go 1.25. The `Tiltfile` watches the same directories, and the Kubernetes manifests still configure PostgreSQL.
- **MongoDB migrations have not been applied.** Nothing in the code runs them.
- **WebSocket endpoint is not secured.** It accepts any origin and has no authentication.
- **No authentication on chat creation.** The caller supplies `user_id`.
- **`POST /invite` is not served.** A stub handler exists in the chat service, but its HTTP router is never started.
- **Addresses are hardcoded** for the API, the chat service and MongoDB.
- **A Go toolchain archive is committed** (`go1.27.4.linux-amd64.tar.gz`, about 70 MB). It should be removed, ideally from history too.
