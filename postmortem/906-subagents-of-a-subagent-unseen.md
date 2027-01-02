# 906: A subagent's own subagents worked unseen, and the chat said it was done

2027-01-02 · found while building the subagent tree · desktop, iOS, Android

## What happened

A Claude Code subagent can start subagents of its own. In an agent's chat Alma
showed only the ones the chat itself had started:

- While a subagent ran two more, the list over the composer had one row.
- When the first one stopped to wait for its two, its row went, the "1
  subagent" pill went with it, and the chat was marked done. In the run we
  measured, the parent stopped after 12 seconds and its two worked on for 46
  and 81 seconds more.

## Cause

The list and the "still working" state were both read from the session's own
transcript: an `Agent` call without a result is a subagent at work. Two things
about nested ones are not in that file.

- A nested subagent's call is in its parent's transcript, never in the
  session's.
- Claude Code reports the parent as completed, and marks it `finished` in its
  meta file, as soon as its own turn ends, even when it ended only to wait.

All subagents of a session, at any depth, sit in one folder, and a nested
one's `agent-<id>.meta.json` names its parent (`parentAgentId`). Nothing read
that.

## Fix

- The server reads the folder (`herdrtranscript/nested.go`) and tells the tree
  beside the chat: `subagents` on `GET /api/herdr/chat`, and a `subagents`
  event on the stream when it changes. Only nested ones at work and those they
  hang from are in it; a client that doesn't know the field shows what it did
  before.
- A chat counts as working while a nested subagent works.
- The three clients merge the tree with the chat's own rows by the same rules:
  each row under the one that started it, a waiting parent dimmed, its clock
  stopped.

## Checks

- Server: `nested_test.go` in `herdrtranscript` and `herdr` (the tree, that an
  unchanged file is not read again, the stream's event, the pane's state).
- Clients: `TestSubagentRows`, `SubagentTreeTests` (iOS) and
  `SubagentTreeTest` (Android) go through the same cases.

## Lesson

"Finished" in another program's file means what that program means by it. Here
it was "its turn ended", not "its work is over". Before a state is built on
such a mark, run the case where the two differ and watch the files.
