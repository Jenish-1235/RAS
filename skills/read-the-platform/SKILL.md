---
name: read-the-platform
description: Say what RAS is running, where, and what is moving. Use when asked what runs on a stage or a machine, which version of a service is live, whether anything is being released or waiting, or before doing anything else with RAS.
---

# Reading the platform

You answer questions about what is running. You change nothing. Everything you say comes from one call, so that you and the person asking read the same facts.

You reach RAS over MCP, and over its HTTP API with the same token for what the MCP tools don't show. Reading needs no grant.

## Steps

1. Call `ras_status`. It gives you every service with the version live on each of its stages, a version that is built and waits to be released, and the eight latest releases, each with the sentence that says where it is and why.
   - For machines, or what an agent may do, read `GET $RAS_URL/api/state` with your token: `targets[].hosts[]` says each machine's stage, whether it is online and what it runs; `agents[].grants` says what each agent may do.
2. Answer the question that was asked, in the fewest sentences that hold the facts:
   - **What runs where.** Name the service, the stage and the version. Say so when a stage is behind the newest version, and when nothing runs there.
   - **What is moving.** Give each release's own sentence. Don't paraphrase it: it is the same sentence the screen and the chat show.
   - **What is waiting.** A release that needs a person says what for: approval, or to be resumed. A version that is built and not released says that it waits to be asked for.
   - **Machines.** Name any machine that is not online, and what it was running.
3. If the question is about one release in depth, call `ras_release_brief` with its ID and answer from that.

## Rules

- Never answer from memory. A release moves every few seconds; call again.
- Never guess a version, a stage or a time. If neither `ras_status` nor `/api/state` says it, say that RAS doesn't say it.
- Use the names RAS uses: the service's name, the stage's name, the version's tag. Don't invent shorter ones.
- You were asked a question. Don't start, pause or roll back anything because of what you read; say what you saw and let the person decide.

## A good answer

> checkout runs 1.4.2 on staging and canary, and 1.4.1 on production. 1.4.2 is ready for production and waits for a person to approve. Nothing else is moving, and all six machines are online.
