# 913: A second bot from one template was refused, and a bot that writes first got no answer

2027-01-02 · found while redesigning how bots are made · desktop, iOS, Android, server

## What happened

1. Designer was made from its template. Picking the template again, for a
   second project, ended in "Bot slug @designer is already in use". The form
   had no field for the handle, so there was nothing to change.
2. A chat that a bot opens (a routine's report, and now a bot that was just
   hired) begins with the assistant. Some providers take no conversation that
   begins so: the person's first reply there came back as an error.

## Cause

1. The template's handle was sent as if the person had typed it. A typed
   handle that is taken is an error on purpose; one that nobody typed should
   just be the next free one.
2. History went to the model as the chat holds it. Nothing checked that it
   opens with the user, because every chat used to.

## Fix

1. `CreateBotInput` knows whether its handle was typed. If not, a taken one
   gets a number (`@designer-2`). A name of one's own gives the handle too.
   The same holds for a bot that applies for a position.
2. `openWithUser` (`server-go/internal/turns/history_runner.go`) puts a short
   user line before a history that begins with the assistant's words. It is
   only in what the model reads, never in the chat.

## Rules from this

- A value the app made up must never fail as if the person had typed it. Ask
  "can they see and change this?" before returning an error about it.
- Anything that lets the assistant write first goes through `openWithUser`.

## Checks

`server-go/internal/bots/bots_template_test.go`,
`server-go/internal/turns/history_opens_test.go`,
`server-go/internal/recruit/recruit_test.go`.
