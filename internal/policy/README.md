# internal/policy

Decides who may do what. A missing rule means no. Layer: core.

## Owns
- `Actor` and `Kind`: a person, an agent or a pipeline (`ci`), each with its own identity.
- `Action`: everything an actor can ask RAS to do. `Phrase` is the action as it reads in a sentence.
- `Grant`: lets one agent take named actions on named services until it expires. `Validate` refuses a grant that gives nothing or too much.
- `Request` and `Decide`: one actor asking to take one action, and the answer.

## Rules
- `Decide` returns nil for yes and an error for no. The error's text is shown to the actor and recorded, so it says what the actor can do about it.
- `Read` is always allowed.
- A person may do everything.
- A pipeline may only `VersionPush`.
- `Retire`, which takes a service down, is for people only: it can't be put in a grant.
- `Attach`, which puts a service under RAS, can be granted to an agent, and only by name: a grant for every service (`*`) doesn't reach a service that doesn't exist yet. Like everything an agent does, it needs a reason.
- A grant ends between an hour and 90 days from when it is made, or says it is `Permanent` and lasts until a person takes it back; one with no end that doesn't say so is refused (`Grant.Validate`, which also holds it to 100 services and 20 actions). A grant recorded with no end before `Permanent` existed still has none (`Grant.Live`).
- `HostInvite`, which lets a machine join, is for people only as well.
- `Change`, attaching again a service that is attached already with a different description, is for people only: the description holds the approvals and checks that guard its releases, so an agent that may attach could otherwise take them away.
- `LedgerRead`, reading every event with all it holds, is for people only. Agents and pipelines still read what happened, without what each event holds beyond its sentence.
- An actor with `Services` set may act on those services and no other, whatever its kind. A project's pipeline is tied this way to the services built from that project.
- An agent can never `Approve`, `SkipWait`, `GrantCreate`, `GrantRevoke`, `HostInvite`, `Change` or `LedgerRead`, whatever its grants say.
- For any other action an agent must give a reason and hold a grant that has not expired and names both the action and the service. A service of `*` means every service.
- Only `ReleaseStart`, `Pause`, `Resume`, `Rollback`, `Drill`, `Review` and `Attach` can be put in a grant.
- An actor of any other kind is refused everything except `Read`.
- The package is pure: no state and no I/O, and the time comes in as `now`.

## Connections
- Imports: none.
- Used by: `internal/engine` (asks `Decide` before every command and when listing what a viewer may do, and validates and keeps grants), `internal/server` and `internal/mcp` (identify the caller as an `Actor`), `cmd/ras` (builds actors from settings).

## Gotchas
- `Decide` trusts the grants it is given. `Grant.Validate` is what keeps `VersionPush` and `Adopt` out of a grant, and the engine calls it when a grant is created.
- `Decide` records nothing. The engine's `allow` writes a refusal to the ledger.
- A new `Action` is allowed to people and refused to pipelines and agents until `Decide` or `grantable` says otherwise. Give it words in `Phrase`.
