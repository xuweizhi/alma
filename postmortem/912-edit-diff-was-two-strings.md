# 912: The diff of a changed file was not a diff

2027-01-02 · desktop (chat, "N files changed", the output panel)

## What happened

The list of changed files under a reply unfolds into what was changed. What
it showed was each edit's `old_string` and `new_string`, one box per edit:

- line numbers started at 1 in every box, whatever line of the file it was;
- nothing around a change was shown, so it was hard to tell where it is;
- a line with one number changed was a whole red line and a whole green one,
  to be compared by eye;
- a file edited three times was three boxes, and a line changed twice was
  shown with a state the file no longer had.

## Why

The views were given the edit's input alone. Where the edit landed is in the
tool's **answer** (`diff`, or `preview` and `start_line` in older chats),
and that was thrown away before the view.

## Fix

- `df_hunks.go` puts the changes of a file together: each is placed by its
  tool's answer, and the hunks are merged as git would show them, with the
  file's own numbers, three lines around and a gap between. Added and removed
  lines are counted from the result.
- `df_words.go` marks the words that changed within a pair of lines.
- The list under a reply, the turn footer of an agent's chat and the output
  panel use the same one.

Chats from before the answer had a `diff` work from its 400-character
preview.

## Lessons

- **A number that isn't known is not shown.** An agent over ACP tells no
  place; its changes come without numbers, never from 1.
- **The older answer can name the wrong line.** The server looked for
  `new_string` from the file's start. When the preview has that text twice,
  or the changes of a file don't fit together (something else changed it in
  between), each is shown by itself.
- **An edit may start and end within a line.** Its line count is the count of
  its line breaks, not of its lines; taking out `"x\ny"` leaves one line, not
  none. `TestDiffComposes` makes thousands of random edits and checks every
  row against the file; it found this and two more that hand-written cases
  did not.
