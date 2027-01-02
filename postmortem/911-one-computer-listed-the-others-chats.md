# 911: With one computer picked, its list was full of another's chats

2027-01-02 · reported by the user with a screenshot · desktop, iOS, Android

## What happened

"This Mac" was ticked in the computer menu, and the sidebar still listed the
chats of a second Mac that is in the same menu. Hours earlier the same two
had been reported for listing the same chats twice (PM-899), and 0.4.3283 had
fixed that for All computers only.

## Cause

The two Macs are paired in Alma and also connected through Herdr Core
(`hc machine add`), so each has the other's terminals in its own snapshot.
PM-899 dropped those copies where several lists are joined. The list of one
computer isn't joined from anything: it showed the snapshot as it came, and
most of that was the other Mac's.

The PM-899 fix answered the words of the report ("listed twice") and the
view in its screenshot. Nobody asked what the other entries of the same menu
show.

## Fix

- One computer's list leaves out the chats that run on the other paired
  computers, with their workspaces, their counts and their "needs you".
- A computer is known by its core id (`machine_id`), never by its name or a
  chat's title. The id is remembered, so the list doesn't fill up again while
  the other computer is off or after a restart.
- What stays: a tab shared with a terminal of its own, a chat its own chat
  started over there (nested under it, PM-814), and the chats of a computer
  that is only connected and not paired, which are listed nowhere else.
- The same on both phones, where the list's filter and the computer picker had
  the same fault.

## Checks

Desktop `TestHdsOneComputer*`, `TestHdsHereIsKept`, `TestSnapshotWithoutCores`.
iOS and Android `HerdrFleetTests`: one computer picked, the other one away,
and what has to stay.

## Lesson

When a rule is added to one choice of a menu, look at every other choice of
it with the same data. The rule is in `docs/far-computers.md`, "Listed once".
