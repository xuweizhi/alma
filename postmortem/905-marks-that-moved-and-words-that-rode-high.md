# 905: A fold mark moved under the pointer, and the title row's words rode high

2027-01-02 · three posts on X with screenshots (@LockUrLep) · desktop

## What happened

- A chat with chats under it has a fold mark after its title. Pointing at the
  row brought out Archive and Delete, the title got shorter, and the mark slid
  left from under the pointer that was going for it.
- In a chat's title row "2 messages", "Outputs" and the dots between them stood
  0.75 pt higher than the icons beside them. The last button's count covered
  half of its icon.
- In Settings, Providers had a robot and Agents had a Git branch. Bots & Rooms
  was in a folded group, far from both.

## Cause

- The row made room for its buttons only while they showed. An earlier fix kept
  the mark still in one layout by guessing the buttons' width (22 pt; Delete is
  20.5), and the other layouts and the bots' rows had none.
- Boxes were centred, ink was not. A line box rounds the font's ascent and
  descent to whole points, and the rounding differs by size: 13 pt words in the
  system font come out right, 12.5 pt ones 0.75 pt high. One nudge for all sizes
  would have fixed one and broken the other.
- The count was a pill laid over the icon's corner, made for a bigger icon.

## Fix

- `sbFoldRoom` keeps the buttons' room free at all times in a row with a fold,
  in every layout. The widths come from `sbDeleteW`, `sbRowActsW` and
  `sbProjActsW`, which the buttons themselves use.
- `tbWordsNudge(c, size)` works out from the interface font's own metrics how
  far words of that size sit from the icons' centre line, and the title row's
  words take that as a margin. The dot is a drawn 2 pt dot, not a character.
- The count stands beside the last icon.
- Providers is a cloud, Agents a robot, and Bots & Rooms comes right after them.

## Checks

- `TestSbFoldAfterTitle` and `TestBotTopicsFoldStill` measure the mark at rest
  and with the pointer on the row.
- `TestTbStripOneCentreLine` measures ink, not boxes: title, count, dot, last
  icon and its figure, in Chinese and English, in the system font and two
  others.

Not covered: `TestE2ETbStrip` stalls on the test host, with and without this
change.

## Lesson

A control that someone is moving the pointer towards must not depend on hover
for its place. And a row of words and icons is lined up by its ink: check it
with pixels, at each size in use.
