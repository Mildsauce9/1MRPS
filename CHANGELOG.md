# Changelog

## Unreleased (`feat/invite-service`)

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
