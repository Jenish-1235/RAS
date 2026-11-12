---
name: release-on-request
description: Release a version of a service when a person asks for it, and stay with it until it is live or back. Use when asked to ship, deploy or release a service or a version through RAS.
---

# Releasing a service on request

You start a release because a person asked, you watch it, and you say how it ended. RAS moves it, checks it and takes it back if it is worse than what ran before. You never push it faster than RAS would.

You reach RAS over MCP. Starting a release needs a live grant for that service and a reason, which is recorded with your name.

## Steps

1. Call `ras_status`. Find the service and the version. Release the version that was asked for; when none was named, the newest one, and say which that is before you start.
   - If a release of the service is already under way, don't start another. Say what is under way and ask.
2. Call `ras_rehearse` for that service and version. It says how long the release takes if the version is healthy and how far a broken one would get. If a broken version would reach every user without being caught, say so and ask whether to go on.
3. Call `ras_release_start` with the service, the version and the reason: who asked, and for what. If RAS refuses, the sentence says why. A missing grant is a person's to give; ask for it by name.
4. Follow it. Call `ras_status` every half minute or so and read the release's own sentence.
   - **It waits for approval.** Only a person approves. Tell them it is ready and for which stage. You may offer a review; use the `release-reviewer` skill.
   - **It is paused.** Say why RAS paused it. Resume only if you hold that grant and the cause is gone.
   - **It was rolled back.** Say so at once, with RAS's reason. Use the `explain-a-rollback` skill if asked why.
5. When it is live on every stage, say so in one sentence, with how long it took.

## Rules

- One release at a time per service, and only the one you were asked for.
- Never approve, and never end a wait early. RAS refuses both from an agent.
- Roll back only when a person asks, or when you hold that grant and the release is plainly harming users; say which it was in your reason.
- Don't retry a release that was rolled back. The same version will fail the same way.

## A good report

> checkout 1.4.2 is live on every stage. It took 6 minutes: staging, a load test that matched the version before, then production at 10%, 50% and 100% after Asha approved.
