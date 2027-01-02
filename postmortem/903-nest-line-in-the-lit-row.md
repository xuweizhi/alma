# 903: The line to a nested chat ran into the selected row

2027-01-02 · user feedback with two screenshots · desktop

## What happened

The chat sidebar's lines from a chat to the chats filed under it, one morning
old, looked wrong in two ways:

- The line stood 0.6 pt left of the title it hangs from, and its arm stopped
  9.5 pt before the child's title, so it touched neither end.
- It began 5.5 pt inside the row over it. On the list's own ground that reads
  as "from the title down". With that row selected, a piece of line stuck up
  into its fill.

## Cause

The line was placed back from the child's row (10 pt before it), not from the
title it belongs to. The step in was 17 pt, too little for a line under the
first letter and an arm outside the child's row.

The test lit only a child. Its parent was never the open chat, which is the
ordinary case: you open a chat, then look at what is under it.

## Fix

- The line stands 13 pt in from the parent's row, under the title's first
  letter, where the Agents list has its own.
- It starts at the foot of the parent's row and its arm ends 1 pt before the
  child's, so no row's ground has line in it.
- A step in is 4 pt wider, which gives the arm its room.

## Checks

`TestSbNestLinesMeet` lights the parent in dark and a child in light, in every
layout, and measures the line against the title and both rows. The old code
fails it with "-0.6 in from the title" and "5.5 over its foot".

## Lesson

A mark drawn over a row has to be looked at with that row lit, and with each
row it touches lit in turn: what is hidden on the list's ground shows on the
selection's.
