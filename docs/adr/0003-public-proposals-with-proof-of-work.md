# ADR-0003: Public proposals with proof-of-work

- Status: Accepted
- Date: 2026-12-14
- Amends: [ADR-0001](0001-single-admin-catalog-and-public-reads.md)

## Context

Visitors want to know whether an object suits the catalog before carrying it to
the library. ADR-0001 limits public endpoints to reads, and there are no visitor
accounts and no email delivery. An anonymous write endpoint attracts bots, while
the project allows no CDN or third-party frontend code.

## Decision

1. `POST /api/proposals` is the single public write. Proposals live in their own
   table, separate from objects, and only the administrator can read them.
2. The proposer follows the outcome with a random secret token. Only its hash is
   stored, and it reveals only the status. No contact data is collected.
3. Submissions require a self-hosted proof-of-work: an HMAC-signed, expiring,
   single-use challenge with a 17-bit SHA-256 target, checked before the body is
   read.
4. Pending proposals are capped at 100 to bound storage.
5. Photos go to a private directory and are served only through an authenticated
   endpoint. They must be JPEG or PNG: WebP decoder fixes in
   `golang.org/x/image` require Go 1.25, and anonymous input must not reach the
   vulnerable decoder.

## Consequences

Positive:

- No third-party service, nothing for visitors to solve, and no personal data
  required.
- Unreviewed content is never publicly reachable.

Negative:

- Proof-of-work raises the cost of spam but does not prove a human is present. A
  determined client can still fill the pending cap and block new proposals until
  the administrator clears it; per-IP limits belong in the reverse proxy.
- A lost link cannot be recovered.
- Redeemed challenges are held in memory, so running several server processes
  would need shared state.

## Alternatives considered

- **External CAPTCHA** — rejected: third-party script and account keys.
- **Simple arithmetic question** — rejected: trivial to script.
- **Contact email with manual replies** — rejected: collects personal data.
- **Upgrading `golang.org/x/image`** — deferred: it requires moving to Go 1.25.
