# 902: A chat of a paired computer rang twice and counted twice

2027-01-02 · found while fixing 899 · desktop

## What happened

With a computer both paired in Alma and connected through Herdr Core, the
sidebar listed each chat twice (899). The same double count was in what the
app tells the user: one question gave two notifications and a 2 on the Dock,
and a chat read under one computer stayed unread under the other.

## Cause

The notifier follows each computer by itself. Both lists hold the terminal, so
both changed, and nothing compared them. The key that stops a repeat within
five seconds holds the computer's id, so it took them for two chats.

## Fix

- One computer speaks for each terminal (`herdr.MeshTellersOf`): its own while
  that one answers, else the first that answers and reaches it. Alerts, the
  Dock number and QQ 2006's sounds and counts go by it.
- Reading a chat marks it read on every computer that lists it. No alert comes
  for a chat that is open by way of another computer.
- A Lead's child on another computer is known by this computer's row of it.
  The alert is the other computer's now, so muting looks at both.

## Checks

`TestMeshTellers`, `TestNotifierTellsAMeshChatOnce`,
`TestHdsTwinsReadAndCountedOnce`. Without the rule the notifier test gets two
alerts and a badge of 2.

## Lesson

When one thing turns out to be in two lists, look for everything that reads
those lists, not only the view in the screenshot: what is drawn, what rings,
what is counted, and what is marked.
