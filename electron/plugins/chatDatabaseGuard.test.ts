import { execFileSync } from 'child_process';
import fs from 'fs';
import { createRequire } from 'module';
import os from 'os';
import path from 'path';
import { pathToFileURL } from 'url';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { guardChatDatabase } from './chatDatabaseGuard';

/** What this test uses of node:sqlite, which the types here don't know. */
interface NodeSqlite {
    DatabaseSync: new (file: string) => {
        isOpen: boolean;
        exec(sql: string): void;
        open(): void;
        close(): void;
        function(name: string, fn: (x: unknown) => unknown): void;
        prepare(sql: string): {
            all(...params: unknown[]): object[];
            get(...params: unknown[]): unknown;
            run(...params: unknown[]): object;
            iterate(): Iterable<unknown>;
            columns(): object[];
            setReadBigInts(on: boolean): void;
        };
    };
}

const require_ = createRequire(import.meta.url);
const BetterSqlite3 = require_('better-sqlite3');

// What the Go server is to the database: another process with its own locks.
function elsewhere(file: string, sql: string): unknown {
    const script = `const B=require(${JSON.stringify(require_.resolve('better-sqlite3'))});const d=new B(process.argv[1]);const q=d.prepare(process.argv[2]);console.log(JSON.stringify(q.reader?q.all():q.run().changes));d.close()`;
    return JSON.parse(execFileSync(process.execPath, ['-e', script, file, sql], { encoding: 'utf8' }));
}

/** A plugin's own ES module, imported as Alma imports one. */
async function plugin(dir: string, name: string, code: string): Promise<Record<string, (...args: unknown[]) => unknown>> {
    const file = path.join(dir, `${name}.mjs`);
    fs.writeFileSync(file, code);
    return import(/* @vite-ignore */ pathToFileURL(file).href);
}

describe('a plugin that opens the chat database', () => {
    let dir: string;
    let file: string;
    let host: InstanceType<typeof BetterSqlite3>;
    const wal = () => (fs.existsSync(`${file}-wal`) ? fs.statSync(`${file}-wal`).ino : 0);

    beforeAll(() => {
        dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-chatdb-')));
        file = path.join(dir, 'chat_threads.db');
        host = new BetterSqlite3(file);
        host.pragma('journal_mode = WAL');
        host.exec("CREATE TABLE t (id INTEGER PRIMARY KEY, s TEXT, b BLOB); INSERT INTO t (s, b) VALUES ('one', x'0102')");
        guardChatDatabase(file, BetterSqlite3);
    });
    afterAll(() => {
        host.close();
        fs.rmSync(dir, { recursive: true, force: true });
    });

    it('leaves the database whole when it closes it', async () => {
        const counter = await plugin(
            dir,
            'counter',
            `import { DatabaseSync } from 'node:sqlite';
             export function count(where) { const db = new DatabaseSync(where, { readOnly: true }); const n = db.prepare('SELECT count(*) AS n FROM t').get().n; db.close(); return n; }`
        );
        const before = wal();
        expect(before).not.toBe(0);
        fs.symlinkSync(file, path.join(dir, 'link.db'));
        for (const where of [file, pathToFileURL(file), `${pathToFileURL(file).href}?mode=ro`, path.join(dir, 'link.db'), Buffer.from(file)]) {
            expect(counter.count(where)).toBe((host.prepare('SELECT count(*) AS n FROM t').get() as { n: number }).n);
            elsewhere(file, "INSERT INTO t (s) VALUES ('go')");
            expect(wal()).toBe(before);
            host.prepare("INSERT INTO t (s) VALUES ('host')").run();
        }
        // Both sides still write one database.
        expect(elsewhere(file, 'SELECT s, count(*) AS n FROM t GROUP BY s ORDER BY s')).toEqual([
            { s: 'go', n: 5 },
            { s: 'host', n: 5 },
            { s: 'one', n: 1 },
        ]);
        expect(elsewhere(file, 'PRAGMA integrity_check')).toEqual([{ integrity_check: 'ok' }]);
    });

    it('answers as node:sqlite does', () => {
        const { DatabaseSync } = require_('node:sqlite') as NodeSqlite;
        const rig = (where: string) => {
            const db = new DatabaseSync(where);
            db.exec('CREATE TABLE IF NOT EXISTS p (id INTEGER PRIMARY KEY, name TEXT, n REAL, b BLOB); DELETE FROM p');
            const add = db.prepare('INSERT INTO p (name, n, b) VALUES ($name, :n, ?)');
            const out: unknown[] = [
                db.isOpen,
                { ...add.run({ $name: 'a', n: 1.5 }, new Uint8Array([7, 8])) },
                { ...db.prepare('INSERT INTO p (name) VALUES (?)').run('b') },
                db.prepare('INSERT INTO p (name) VALUES (?)').all('c'),
                db.prepare('INSERT INTO p (name) VALUES (?)').get('d'),
                { ...db.prepare('INSERT INTO p (name) VALUES (?) RETURNING id').run('e') },
                { ...(db.prepare('INSERT INTO p (name) VALUES (?) RETURNING id').get('f') as object) },
                db
                    .prepare('SELECT id, name, n FROM p WHERE name <> @not ORDER BY id')
                    .all({ not: 'd' })
                    .map(r => ({ ...r })),
                db.prepare('SELECT 1 WHERE 0').get(),
                [...new Uint8Array((db.prepare('SELECT b FROM p WHERE id = 1').get() as { b: Uint8Array }).b)],
                db
                    .prepare('SELECT id AS i FROM p')
                    .columns()
                    .map(c => ({ ...c })),
            ];
            const seen: unknown[] = [];
            for (const row of db.prepare('SELECT id FROM p ORDER BY id').iterate()) {
                seen.push((row as { id: number }).id);
                db.prepare('UPDATE p SET n = ? WHERE id = ?').run(9, (row as { id: number }).id);
            }
            const big = db.prepare('SELECT 9007199254740993 AS v');
            big.setReadBigInts(true);
            out.push(seen, (big.get() as { v: bigint }).v);
            db.function('twice', x => Number(x) * 2);
            out.push((db.prepare('SELECT twice(21) AS v').get() as { v: number }).v);
            expect(() => db.prepare('SELECT x FROM nowhere')).toThrow(/no such table/);
            expect(() => db.open()).toThrow(/already open/);
            db.close();
            expect(() => db.prepare('SELECT 1')).toThrow(/not open/);
            out.push(db.isOpen);
            return out;
        };
        const real = rig(path.join(dir, 'other.db'));
        expect(new DatabaseSync(path.join(dir, 'other.db')).constructor.name).toBe('DatabaseSync'); // any other file: untouched
        expect(rig(file)).toEqual(real);
        host.exec('DROP TABLE p');
    });

    it('may not bring a native SQLite of its own to it', () => {
        const source = path.dirname(require_.resolve('better-sqlite3/package.json'));
        const own = path.join(dir, 'node_modules', 'better-sqlite3');
        const whole = { recursive: true, dereference: true };
        fs.cpSync(source, own, { ...whole, filter: from => !/\/(deps|src)$/.test(from) });
        let from = source;
        for (const name of ['bindings', 'file-uri-to-path']) {
            from = path.dirname(createRequire(path.join(from, 'package.json')).resolve(`${name}/package.json`));
            fs.cpSync(from, path.join(dir, 'node_modules', name), whole);
        }
        const Own = createRequire(path.join(dir, 'main.js'))('better-sqlite3');
        expect(Own).not.toBe(BetterSqlite3);
        const before = wal();
        expect(() => new Own(file)).toThrow(/second copy of SQLite/);
        expect(wal()).toBe(before);
        const db = new Own(path.join(dir, 'mine.db'));
        expect(db.prepare('SELECT 1 AS v').get()).toEqual({ v: 1 });
        db.close();
    });
});
