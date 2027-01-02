# 910: A plugin that read the chat database could make Alma lose chats

2027-01-02 · GitHub: #1422, #1811 · backend (plugins)

## What happened

Some plugins read `chat_threads.db` by themselves: a statistics page, a
search index. They opened it with `node:sqlite`, or with a SQLite of their
own, looked, and closed it. Later chats were missing after a restart, or the
database would not open any more ("database disk image is malformed").

Plugins run inside the backend's process, and the backend holds the same file
open with better-sqlite3. SQLite guards a file with POSIX locks, and those
belong to the process, not to the one who took them: when **any** part of the
process closes **any** handle on the file, every lock the process has on it is
gone. One copy of SQLite knows this and waits with its closes. Two copies
don't know of each other. So:

1. The plugin's SQLite opens the file and closes it. Alma's locks are gone;
   Alma doesn't notice.
2. Another process (the Go server, the `alma` command) opens the database and
   closes it. Nobody seems to hold it, so it folds the write-ahead log into
   the file and deletes the log.
3. Alma goes on writing into the deleted log. Nobody else sees what it
   writes, and it is gone when Alma ends.

Shown with two processes and the packaged runtime: after a plugin's
open-and-close, the row written next was visible to the host only. Apple's
`sqlite3` command keeps the log when it closes, so checking with it shows
nothing wrong.

## Fix

`electron/plugins/chatDatabaseGuard.ts`, switched on before the first plugin
loads:

- `node:sqlite` still opens the chat database, but what the plugin gets is the
  same API over Alma's own copy of SQLite. There is one copy, so closing is
  safe, and plugins that read this way work unchanged.
- A plugin's own native SQLite is refused for this one file, with an error
  that says what to use instead. Every other file opens as before.
- The same file under another name (a `file:` address, a link) is the same
  file.

The plugin guide and the plugin-creator skill say how to read the chats.

Not covered: reading or copying the database **file** with `fs` inside a
plugin drops the locks in the same way, and so does `ATTACH` from another
database. Databases that are already broken are not repaired.

## Checks

- `electron/plugins/chatDatabaseGuard.test.ts`: the first test fails without
  the guard (the host's next row is lost to other processes).
- The bundled server with a plugin that opens and closes the database every
  second while another process does the same: every new chat was seen by both.

## Lesson

One process, one SQLite per file. Code that isn't ours and runs in our
process shares our locks, so the door to the database has to be ours too.
