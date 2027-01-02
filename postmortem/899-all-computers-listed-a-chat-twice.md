# 899: With All computers on, a chat was listed twice, under two names

2027-01-02 · reported by the user with a screenshot · desktop

## What happened

With All computers selected, the sidebar showed a chat "Magpie logo" under
This Mac. After switching to hq, the computer it runs on, no chat had that
name. It was there, pinned, as "watch github and discord", and the same
All computers list showed that row as well, further up. Both lists were
several hundred chats long and mostly the same chats.

## Cause

Two computers that are paired in Alma can also be connected through Herdr Core
(`hc machine add`). Then each has the other's terminals among its own, and the
list of all computers got each chat from both.

- The phones had met this before (`ee789a4c04`) and drop the copy. The
  desktop's All computers view came later and was written without the rule:
  it put the lists one after the other.
- The copy had the terminal's title, its own computer the name given to its
  tab. Since 0.4.3252 the copy takes that name too, so the Mac in the
  screenshot most likely ran an older version. The double listing was still
  there in the newest one.

## Fix

- A chat is listed once, under its own computer, with the name and the pin it
  has there. Rows are the same when the terminal is (`herdr.Pane.MeshKey`),
  never by title.
- The copy shows while the owner isn't answering, after 30 seconds, so a
  short break doesn't make hundreds of rows come and go.
- An agent that one of this computer's own chats started on another computer
  stays under that chat, and isn't listed there a second time (PM-814).
- An open chat that is such a copy highlights the row that stands for it.
- ⌘K lists each chat once too, and finds it by either name.

## Checks

`TestHdsListOnce`, `TestHdsOnceMemoGrace`, `TestHdsAllComputers*`,
`TestPalAgentsListAChatOnce`, `TestPaneMeshKey`. The window tests have two
computers that each list the other's chats, and fail without the rule.

## Lesson

A view that joins lists from several computers has to ask whether one thing
can be in two of them. The phones' answer was in the code and in no document;
it is in `docs/far-computers.md` now ("Listed once").
