# chats/slack

Tells a chat channel what RAS has to say, through an incoming webhook. Layer: adapter.

## Owns
- `Webhook`: a channel's incoming webhook, and `Post`, which sends one message with an optional link.

## Rules
- The webhook's address is a secret: whoever has it can post to the channel. No error from this package quotes it, so it can't reach a log.
- A message is plain text. The characters Slack reads as markup (`&`, `<`, `>`) are escaped, so what a release or a person is called can't turn into a link or a mention.
- A message takes at most ten seconds. An answer that isn't 2xx is an error with the status and the first of what the chat said. A 4xx other than 408 and 429 is a `Refused`: the chat will never take that message as it is.
- It only posts. It reads nothing from the chat and takes no commands from it.

## Connections
- Imports: the standard library only.
- Used by: `cmd/ras`, which hands it the news the engine lists.

## Gotchas
- Mattermost and other chats that accept Slack's incoming-webhook format work with the same adapter.
