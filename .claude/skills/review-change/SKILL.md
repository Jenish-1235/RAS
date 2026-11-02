---
name: review-change
description: Review a RAS branch or pull request against the project's engineering rules before it merges. Use when asked to review a change, a PR or a diff in this repository.
---

# Reviewing a change in RAS

Review the diff against `main` (`git diff main...HEAD`). Read `AGENTS.md` and the skill for each language the diff touches (`go-code`, `web-code`) before you start.

Report only real findings. Each finding names the file and line, the rule it breaks or the bug it causes, and a concrete fix. If nothing is wrong, say so.

## Check, in this order

1. **Correctness.** Does the code do what the design note says? Look at partial failures, retries, repeated requests, timeouts and the unknown outcomes of calls to other systems.
2. **Security.**
   - Is every action authenticated and checked by policy?
   - Is every input bounded and validated at the edge?
   - Could a credential, token or secret reach a log, an event, an error message or an API response?
   - Is any shell command built from input?
   - Does an agent get a path a person doesn't?
3. **Architecture.**
   - Do imports point the way `AGENTS.md` says?
   - Is there a business rule in a surface (server, MCP, CLI, dashboard)?
   - Does a port have more than three methods, or live in the wrong package?
4. **YAGNI and simplicity.**
   - Is there anything the change doesn't need now: an interface with one implementation, an option nobody sets, a helper with one caller, a dependency?
   - Could the same behavior be written with less code?
5. **Readability.** Do names reveal intent? Can each function be understood without opening other files? Do comments explain why, and only why?
6. **Tests.** Does every behavior change have a test that proves it? Would each test fail if the behavior broke? Are the fakes small and hand-written?
7. **Housekeeping.**
   - Is the PR at or below 500 changed lines?
   - Are package READMEs and the root README updated where needed?
   - Do `make lint` and `make test` pass?

## Tone

Be direct and specific. Lead with the most serious finding.
