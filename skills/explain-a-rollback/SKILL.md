---
name: explain-a-rollback
description: Say why a release was rolled back and what would have to change for the next one to pass. Use when a release failed, was rolled back or was paused by RAS, and someone asks what happened.
---

# Explaining a rollback

RAS took a release back. The person who asks wants three things: what failed, whether users were affected, and what to do next. Everything you need is in RAS's record, in order, with times. You read it; you change nothing.

You reach RAS over MCP. Reading needs no grant.

## Steps

1. Use the ID you were given, or call `ras_status` to find the release. It lists only the eight latest releases; for an older one, ask for its ID.
2. Call `ras_release_brief` with the release ID. Read:
   - the release's sentence: it names the step that failed, on which stage, and the number or the words that failed it;
   - which stages it had reached, and whether production was one of them;
   - the service's last releases: whether this is the first failure or one of several.
3. Place the failure. It is one of these, and the sentence tells you which:
   - **A check during a hold.** The error rate or the latency of the new version passed its limit while it took traffic. The numbers are in the sentence.
   - **A job.** A migration or a test ended badly. RAS kept the last line it printed; quote it exactly.
   - **The load test.** Too many requests failed, or the new version answered slower than the one before by more than it may.
   - **The target refused it.** The version wouldn't start or didn't pass its health check. RAS quotes what the machine said, such as a secret that is missing and where it goes.
   - **A person or an agent stopped it.** The record names them and their reason.
4. Say whether users were affected: which stages took the new version, at what share of traffic, for how long. A release that failed on staging affected nobody.
5. Say what would have to change. Stay with what the record shows: the failing number, the job's last line, the missing secret. If the cause is in the code, say where the evidence points and stop there.

## Rules

- Quote RAS's words and numbers. Don't round them and don't soften them.
- Don't guess a cause the record doesn't show. "The record doesn't say" is an answer.
- Don't start the release again, and don't suggest raising a limit so that it passes.
- If the same step failed in the service's last releases, say so first: it is the most useful fact.

## A good explanation

> checkout 1.4.3 was rolled back on staging after 2 minutes; production never saw it. Its load test answered at 212 ms at the 95th percentile, against 61 ms for 1.4.2, which is more than the 50% it may be slower. The two releases before it passed the same test. Nothing has to be put right on the machines: 1.4.2 is running everywhere.
