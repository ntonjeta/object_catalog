# Object Catalog Specification

Status: current  
Decision record: [ADR-0001: Single-admin catalog with public reads](adr/0001-single-admin-catalog-and-public-reads.md)

## Overview

The object catalog is a web application for browsing, searching, and managing
objects. The catalog is publicly readable. A single administrator account,
created out of band, manages objects, categories, and photos.

The backend is plain Go following Hexagonal architecture. The frontend is a
small vanilla HTML/CSS/JavaScript application embedded in the Go binary. SQLite
is the initial database adapter.

## Users and access

- There is no public signup.
- The initial and only account is an administrator, created with the
  `create-admin` command.
- The administrator password is read from the `ADMIN_PASSWORD` environment
  variable, validated, and stored as a bcrypt hash.
- Authentication uses opaque session tokens. Only a SHA-256 hash of each token
  is stored in SQLite; the raw token lives in an `HttpOnly`, `SameSite=Lax`
  cookie. `Secure` is configurable through `COOKIE_SECURE`.
- Public access:
  - `GET /api/objects`
  - `GET /api/objects/{id}`
  - `GET /api/categories`
  - `GET /api/categories/{id}`
  - `GET /api/proposals/challenge`
  - `POST /api/proposals`, the only public write, with a solved challenge
  - `POST /api/proposals/status`, with the proposal's secret token
- Any other write access, account access, and logout require an authenticated session.
  Until additional roles exist, every authenticated user is the administrator.
- The administrator may change their password or delete their account. If the
  account is deleted, a new administrator can be created with the CLI command.

## Features

### Object management

Objects have:

- `id`
- `name` (required)
- `description`
- `image_path` (optional public URL) — the cover; mirrors the first uploaded
  image when the image list has one
- `images` (ordered list of uploaded images, at most 10)
- `busy` flag and optional `busy_until` timestamp
- optional category
- tags
- `created_at` and `updated_at`

The administrator can create, update, and delete objects. Updating an object can
replace or remove its photo. The administrator can also add images to an object,
remove individual images, and reorder them. Deleting an object deletes its
stored photos.

Only the administrator can mark an object busy (taken). A busy object may have a
`busy_until` timestamp and becomes available automatically after that time.
Releasing clears both the flag and the expiry immediately. Public reads expose
the effective busy state.

### Photo uploads

- Photos are uploaded with object creation or update using
  `multipart/form-data`.
- Additional images are appended with `POST /api/objects/{id}/images` using
  `multipart/form-data`; the repeatable field `images` carries the files. An
  object holds at most 10 images, each up to 5 MiB.
- Images are addressed by id: `DELETE /api/objects/{id}/images/{imageId}`
  removes one image and renumbers the rest;
  `PATCH /api/objects/{id}/images/order` reorders the list with the complete
  ordered set of image ids.
- The first image of the ordered list is the cover: `image_path` is kept in
  sync with it. Reordering or removing the first image moves the cover to the
  new first entry; emptying the list clears `image_path`. Setting
  `remove_photo=true` on an update clears the cover and removes every image in
  the list.
- Storage root is `UPLOAD_DIR` (default `./static`); files are written to
  `UPLOAD_DIR/uploads/<random>.<ext>`.
- Public URL is `/static/uploads/<random>.<ext>`.
- Accepted content: JPEG, PNG, and WebP, up to 5 MiB.
- Validation is based on sniffed content and image decoding, not the client
  filename or declared content type.
- Filenames are generated with `crypto/rand`; client filenames are never used.
- Replacing a photo deletes the old file after a successful database update.
- Creating or updating an object cleans up a newly saved photo when the
  database operation fails. Multi-image uploads roll back the same way: when
  the list write fails, every newly saved file is deleted.
- Deleting an object deletes its cover and every file in its image list.
- Imported `photo_url` covers stay out of the image list; a remote or
  root-relative cover is replaced by the first uploaded image.
- Uploaded files are served with `X-Content-Type-Options: nosniff`; directory
  listings are disabled. SVG and HTML uploads are rejected.

### Categorization

Categories have unique, case-insensitive names. The administrator can create,
rename, and delete categories. Deleting a category leaves its objects intact and
uncategorized.

### Object proposals

Visitors can ask whether an object suits the catalog before bringing it in
([ADR-0003](adr/0003-public-proposals-with-proof-of-work.md)).

- A proposal has a name (required, at most 200 characters), a description
  (required, at most 5000), and one optional photo (at most 5 MiB).
- Only the administrator can read proposals. They accept, reject, or delete
  them, and may change a decision later. Accepting does not create an object.
- The proposer receives a secret token once, shown as a
  `/#proposta/<token>` link. It reveals only the status and decision time.
  Only the token's SHA-256 hash is stored; a lost link cannot be recovered.
- Photos are stored in `UPLOAD_DIR/proposals`, which is never served under
  `/static/`. Only JPEG and PNG are accepted; the frontend converts every
  selected image to JPEG first.
- Deleting a proposal deletes its photo and invalidates its link.
- At most 100 proposals can be pending; further submissions fail with
  `conflict` until some are decided or deleted.

Every submission needs a proof-of-work challenge:

- `GET /api/proposals/challenge` returns `{"challenge", "difficulty"}`.
- The client finds a string of at most 20 bytes such that
  `SHA-256(challenge + "." + solution)` starts with `difficulty` zero bits, and
  sends both in the `X-Challenge` and `X-Challenge-Solution` headers. They are
  checked before the request body is read.
- A challenge expires after 5 minutes, works once (even when the submission is
  then rejected), and does not survive a server restart.

The challenge makes bulk spam costly but does not stop a determined bot. Behind
nginx, also apply `limit_req` to `POST /api/proposals`.

### Search and pagination

`GET /api/objects` supports:

- `q` — case-insensitive match against object name, description, category name,
  and tags.
- `category` — exact category name, case-insensitive.
- `tag` — exact normalized tag.
- `limit` — default 20, maximum 100.
- `offset` — non-negative.

Results are ordered newest first.

### Frontend

The embedded frontend provides:

- public browsing, search, category filtering, tag filtering, and pagination;
- object thumbnails and photo previews;
- an object detail dialog opened by clicking a card (or `#object/{id}` deep
  link): full description, image gallery with main view, previous/next arrows,
  and selectable thumbnails, availability badges, tags, and added/updated dates;
  administrators additionally get an edit shortcut inside the dialog;
- administrator login and logout;
- object create/edit/delete with photo upload/replacement/removal;
- an image strip in the object dialog: add multiple files, remove individual
  images, and reorder them; card thumbnails keep using the cover;
- client-side compression of selected images before upload: each image is
  scaled down (never up) so the longest edge is at most 1600 px and re-encoded
  as JPEG at quality 0.8 onto a white background, which also flattens alpha.
  The 5 MiB per-file limit is checked against the compressed result; the
  server still enforces its own 5 MiB limit (`MaxPhotoBytes`).
- administrator busy marking/release, with an availability badge for public
  readers;
- category create/rename/delete;
- a public proposal form, which solves the challenge in a Web Worker
  (`web/static/pow-worker.js`), and a status dialog opened by the proposal
  link;
- an administrator panel to review proposals, filtered by status.

There is no frontend build step and no external CDN dependency.

## Code structure

Strict Hexagonal architecture:

```
cmd/server/             server and create-admin commands
internal/domain/        dependency-free models, validation, sentinel errors
internal/usecase/       business logic and outbound ports
internal/adapter/http/  HTTP adapter, JSON/multipart handling, auth middleware
internal/adapter/sqlite/ SQLite repositories and schema migrations
internal/adapter/filestore/ local photo storage
internal/app/           composition root
web/                    embedded HTML/CSS/JavaScript
e2e/                    end-to-end HTTP tests
```

- Interfaces are declared only where a use case consumes them (repository and
  photo-store ports). Interfaces are not created preemptively.
- The HTTP adapter depends on use cases, not repositories.
- Domain code has no adapter, HTTP, SQL, or filesystem dependencies.
- Follow Effective Go practices:
  <https://go.dev/doc/effective_go>.

## Data model

- `users` — administrator identity, unique email, bcrypt password hash.
- `sessions` — hashed session token, user reference, expiry.
- `categories` — unique case-insensitive name.
- `objects` — name, description, `image_path`, `busy`, optional `busy_until`,
  optional category reference.
- `object_tags` — composite primary key `(object_id, tag)`.
- `object_images` — ordered images per object: random `id`, `object_id`,
  `position`, `file_name` (the bare stored file name, never a URL).
- `proposals` — unique `token_hash`, name, description, `photo_file` (bare file
  name in the private store), `status` (`pending`, `accepted`, `rejected`),
  `created_at`, optional `decided_at`.

Constraints:

- Foreign keys are enforced.
- Deleting a user cascades sessions.
- Deleting a category sets `objects.category_id` to null.
- Deleting an object cascades tags and images.
- `object_images` enforces `UNIQUE (object_id, position)`.
- Schema creation is idempotent. Existing databases are migrated by renaming
  `objects.photo_path` to `objects.image_path`, by adding
  `objects.image_path`, `objects.busy`, and `objects.busy_until` when absent,
  and by backfilling one `object_images` row at position 0 for each object
  whose `image_path` is a bare uploaded file name. URLs and root-relative
  paths are excluded; the backfill is rerun-safe.

## HTTP API

| Method | Path | Access |
| --- | --- | --- |
| `POST` | `/api/auth/login` | public |
| `POST` | `/api/auth/logout` | admin |
| `GET` | `/api/auth/me` | admin |
| `PUT` | `/api/account/password` | admin |
| `DELETE` | `/api/account` | admin |
| `GET` | `/api/categories` | public |
| `GET` | `/api/categories/{id}` | public |
| `POST` | `/api/categories` | admin |
| `PATCH` | `/api/categories/{id}` | admin |
| `DELETE` | `/api/categories/{id}` | admin |
| `GET` | `/api/objects` | public |
| `GET` | `/api/objects/{id}` | public |
| `POST` | `/api/objects` | admin |
| `PATCH` | `/api/objects/{id}` | admin |
| `PATCH` | `/api/objects/{id}/busy` | admin |
| `POST` | `/api/objects/{id}/images` | admin |
| `PATCH` | `/api/objects/{id}/images/order` | admin |
| `DELETE` | `/api/objects/{id}/images/{imageId}` | admin |
| `DELETE` | `/api/objects/{id}` | admin |
| `GET` | `/api/proposals/challenge` | public |
| `POST` | `/api/proposals` | public, with solved challenge |
| `POST` | `/api/proposals/status` | public, with proposal token |
| `GET` | `/api/proposals` | admin |
| `GET` | `/api/proposals/{id}/photo` | admin |
| `PATCH` | `/api/proposals/{id}` | admin |
| `DELETE` | `/api/proposals/{id}` | admin |

Object create/update accept both JSON and `multipart/form-data`. Multipart
fields are `name`, `description`, `category_id`, `tags` (comma-separated), and
`photo`; updates additionally accept `remove_photo=true`. JSON updates accept
`remove_photo` as a boolean but cannot upload a photo. Extra images upload
through `POST /api/objects/{id}/images` with `multipart/form-data`, repeating
the field `images` per file (at most 10 images per object, 5 MiB each).
Reordering sends `PATCH /api/objects/{id}/images/order` with
`{"image_ids":["<id>", …]}` — every current image id exactly once, in the
desired order. Over-cap uploads and invalid permutations fail with
`invalid_input`; unknown object or image ids fail with `not_found`.

Busy state is changed with `PATCH /api/objects/{id}/busy`. To mark an object
taken, send `{"busy":true,"busy_until":"<RFC3339 timestamp>"}`; `busy_until` is
required and must be in the future. To release it, send `{"busy":false}`.
Successful object responses include `image_path` (empty when absent), `images`
(the ordered list as `{"id", "url", "position"}` entries, `[]` when the object
has none; the first uploaded image is mirrored in `image_path`), `busy`
(the effective state at read time), `busy_until`. A create or update that stores its
cover reports that cover in `image_path` immediately, but its `images` list is
authoritative only on subsequent reads: the response of `POST /api/objects` and
of `PATCH /api/objects/{id}` may carry `images: []` even though the stored file
is already row 0, so clients refresh the list from `GET`.

`POST /api/proposals` takes `multipart/form-data` with `name`, `description`,
and an optional `photo`, and returns `201` with `{"token"}`.
`POST /api/proposals/status` takes `{"token"}` and returns
`{"status", "decided_at"}`; the token travels in the body to stay out of access
logs. `GET /api/proposals` accepts `status`, `limit` (default 20, maximum 100),
and `offset`, and returns newest first. `PATCH /api/proposals/{id}` takes
`{"status":"accepted"}` or `{"status":"rejected"}`. Proposal responses include
`photo_url`, empty when there is no photo.

Errors use:

```json
{"error":{"code":"invalid_input","message":"..."}}
```

Codes: `invalid_input` (400), `unauthorized` (401), `not_found` (404),
`conflict` (409), `internal` (500).

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | HTTP listen address |
| `DB_PATH` | `catalog.db` | SQLite database path |
| `UPLOAD_DIR` | `./static` | Root for uploaded photos |
| `SESSION_TTL` | `24h` | Session lifetime |
| `COOKIE_SECURE` | `false` | Set the session cookie `Secure` flag |
| `LOG_LEVEL` | `info` | Log verbosity: `debug`, `info`, `warn` or `error` |
| `ADMIN_PASSWORD` | — | Required only by `create-admin` |

Logging uses `log/slog` text output on stderr. `info` records state changes
(logins, catalog and proposal writes, storage failures) and one access line per
request; `debug` adds lookups, rejected inputs and storage details. Passwords,
session tokens and proposal tokens are never logged.

Commands:

```bash
ADMIN_PASSWORD='password123' go run ./cmd/server create-admin -email admin@example.com
go run ./cmd/server
```

## Testing

- Unit tests use the `testing` package.
- End-to-end tests exercise the real HTTP handler with `httptest`, a temporary
  SQLite database, and a temporary upload directory.
- Every endpoint is covered, including validation, duplicate/conflict cases,
  unauthorized writes, missing records, pagination, search combinations, photo
upload/serve/replace/remove/delete, multi-image upload/serve/reorder/remove
  with the per-object cap and cascade file cleanup on object delete, busy
  marking/release/expiry, and legacy schema migration.
- Third-party services are not used; none need mocks.
- Frontend static serving is covered by E2E tests. A headless Chromium smoke test
  verifies login, category CRUD, photo upload, thumbnails, search, edit/remove,
  delete, and logout.

Commands:

```bash
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
```

## Dependencies

- Go 1.24.
- `modernc.org/sqlite` — pure-Go SQLite driver, no CGO.
- `golang.org/x/crypto/bcrypt` — password hashing.
- `golang.org/x/image/webp` — WebP validation.

New database adapters can be added behind the use-case repository ports.

## Out of scope

- Public registration and multi-user roles.
- Account settings UI.
- External object storage or CDN delivery.
- Versioned migration tooling beyond additive schema changes.
