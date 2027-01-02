/**
 * Plugins run inside this process, and some read Alma's chat database with
 * `node:sqlite`. That is a second copy of SQLite on a file better-sqlite3
 * already holds open. POSIX file locks belong to the process, not to the
 * library: when the plugin's copy closes the file, every lock this process has
 * on it is gone. The Go server then takes itself for the only user of the
 * database, removes the `-wal` file this side still writes to, and from there
 * the two sides write different databases into one file: "FOREIGN KEY
 * constraint failed", lost messages, in the end "database disk image is
 * malformed" (GitHub: #1422, #1811; postmortem 910).
 *
 * So a plugin that opens the chat database gets Alma's own copy of SQLite
 * behind the same API (one library shares its locks and closes safely). A
 * plugin that brings a native SQLite of its own is refused for this one file.
 * Every other database opens as before.
 */
import fs from 'fs';
import Module, { createRequire } from 'module';
import path from 'path';
import { fileURLToPath } from 'url';

/** The part of better-sqlite3 this needs. */
interface SharedStatement {
    reader: boolean;
    source: string;
    all(...params: unknown[]): unknown[];
    get(...params: unknown[]): unknown;
    run(...params: unknown[]): { changes: number | bigint; lastInsertRowid: number | bigint };
    iterate(...params: unknown[]): IterableIterator<unknown>;
    columns(): { name: string; column: string | null; table: string | null; database: string | null; type: string | null }[];
    safeIntegers(on?: boolean): unknown;
    raw(on?: boolean): unknown;
}
interface SharedDatabase {
    inTransaction: boolean;
    prepare(sql: string): SharedStatement;
    exec(sql: string): unknown;
    pragma(sql: string): unknown;
    function(name: string, options: Record<string, unknown>, fn: (...args: unknown[]) => unknown): unknown;
    aggregate(name: string, options: Record<string, unknown>): unknown;
    backup(file: string): Promise<{ totalPages: number }>;
    unsafeMode(on?: boolean): unknown;
    close(): unknown;
}
export type SharedDatabaseConstructor = new (file: string, options?: { readonly?: boolean; timeout?: number }) => SharedDatabase;

interface OpenOptions {
    open?: boolean;
    readOnly?: boolean;
    enableForeignKeyConstraints?: boolean;
    timeout?: number;
    readBigInts?: boolean;
    returnArrays?: boolean;
}

/** The file an open asks for: a path, a file: URL or URI, or its bytes. */
function fileOf(location: unknown): string | null {
    let s: string;
    if (location instanceof URL) s = location.href;
    else if (location instanceof Uint8Array) s = Buffer.from(location).toString('utf8');
    else if (typeof location === 'string') s = location;
    else return null;
    if (/^file:/i.test(s)) {
        try {
            const url = new URL(s);
            url.search = '';
            url.hash = '';
            return fileURLToPath(url);
        } catch {
            // SQLite also takes file:relative/path?mode=ro, which is no URL.
            s = s.slice(5).replace(/[?#].*$/, '');
        }
    }
    return s && s !== ':memory:' ? path.resolve(s) : null;
}

/** Whether both names lead to one file, through links too. Opens nothing. */
function sameFile(a: string, b: string): boolean {
    if (a === b) return true;
    try {
        const x = fs.statSync(a, { bigint: true });
        const y = fs.statSync(b, { bigint: true });
        return x.ino !== 0n && x.ino === y.ino && x.dev === y.dev;
    } catch {
        return false;
    }
}

/** node:sqlite takes `$id`, `:id` and `@id` as well as `id`; better-sqlite3 only `id`. */
function bound(params: unknown[]): unknown[] {
    const named = params[0];
    if (!named || typeof named !== 'object' || ArrayBuffer.isView(named)) return params;
    const bare: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(named)) bare[key.replace(/^[$:@]/, '')] = value;
    // better-sqlite3 wants the unnamed ones first; each finds its place by kind.
    return [...params.slice(1), bare];
}

class SharedStatementSync {
    constructor(
        private readonly statement: SharedStatement,
        private readonly database: SharedDatabase
    ) {}

    all(...params: unknown[]): unknown[] {
        if (this.statement.reader) return this.statement.all(...bound(params));
        this.statement.run(...bound(params));
        return [];
    }

    get(...params: unknown[]): unknown {
        if (this.statement.reader) return this.statement.get(...bound(params));
        this.statement.run(...bound(params));
        return undefined;
    }

    run(...params: unknown[]): unknown {
        if (!this.statement.reader) return this.statement.run(...bound(params));
        this.statement.all(...bound(params)); // INSERT … RETURNING
        return this.database.prepare('SELECT changes() AS changes, last_insert_rowid() AS lastInsertRowid').get();
    }

    iterate(...params: unknown[]): IterableIterator<unknown> {
        return this.statement.reader ? this.statement.iterate(...bound(params)) : this.all(...params)[Symbol.iterator]();
    }

    columns(): unknown[] {
        return this.statement.reader ? this.statement.columns() : [];
    }

    get sourceSQL(): string {
        return this.statement.source;
    }

    get expandedSQL(): string {
        return this.statement.source;
    }

    setReadBigInts(on: boolean): void {
        this.statement.safeIntegers(on);
    }

    setReturnArrays(on: boolean): void {
        if (this.statement.reader) this.statement.raw(on);
    }

    setAllowBareNamedParameters(): void {}

    setAllowUnknownNamedParameters(): void {}
}

/** node:sqlite's DatabaseSync for the chat database, on better-sqlite3. */
class SharedDatabaseSync {
    private database: SharedDatabase | null = null;

    constructor(
        private readonly Database: SharedDatabaseConstructor,
        private readonly file: string,
        private readonly options: OpenOptions
    ) {
        if (options.open !== false) this.open();
    }

    private get db(): SharedDatabase {
        if (!this.database) throw Object.assign(new Error('database is not open'), { code: 'ERR_INVALID_STATE' });
        return this.database;
    }

    open(): void {
        if (this.database) throw Object.assign(new Error('database is already open'), { code: 'ERR_INVALID_STATE' });
        const db = new this.Database(this.file, { readonly: this.options.readOnly === true, timeout: this.options.timeout ?? 0 });
        if (this.options.enableForeignKeyConstraints === false) db.pragma('foreign_keys = OFF');
        // node:sqlite lets other statements run while one is being iterated.
        db.unsafeMode(true);
        this.database = db;
    }

    close(): void {
        this.db.close();
        this.database = null;
    }

    [Symbol.for('nodejs.dispose')](): void {
        if (this.database) this.close();
    }

    get isOpen(): boolean {
        return this.database !== null;
    }

    get isTransaction(): boolean {
        return this.db.inTransaction;
    }

    location(): string {
        return this.file;
    }

    exec(sql: string): void {
        this.db.exec(sql);
    }

    prepare(sql: string): SharedStatementSync {
        const statement = new SharedStatementSync(this.db.prepare(sql), this.db);
        if (this.options.readBigInts) statement.setReadBigInts(true);
        if (this.options.returnArrays) statement.setReturnArrays(true);
        return statement;
    }

    function(name: string, options: unknown, fn?: unknown): void {
        const given = (typeof options === 'function' ? {} : options) as Record<string, unknown>;
        const call = (typeof options === 'function' ? options : fn) as (...args: unknown[]) => unknown;
        this.db.function(
            name,
            {
                deterministic: given.deterministic === true,
                directOnly: given.directOnly === true,
                varargs: given.varargs === true,
                safeIntegers: given.useBigIntArguments === true,
            },
            call
        );
    }

    aggregate(name: string, options: Record<string, unknown>): void {
        this.db.aggregate(name, options);
    }

    backupTo(file: string): Promise<number> {
        return this.db.backup(file).then(done => done.totalPages);
    }
}

interface NodeSqlite {
    DatabaseSync: new (...args: unknown[]) => object;
    backup?: (source: object, file: unknown, ...rest: unknown[]) => Promise<number>;
}

/** Loads node:sqlite without its "experimental feature" line in Alma's log. */
function nodeSqlite(): NodeSqlite | null {
    const emitWarning = process.emitWarning;
    process.emitWarning = (() => {}) as typeof process.emitWarning;
    try {
        return createRequire(import.meta.url)('node:sqlite') as NodeSqlite;
    } catch {
        return null; // a Node without it: nothing to guard
    } finally {
        process.emitWarning = emitWarning;
    }
}

const REFUSED =
    "Alma's chat database can't be opened with a second copy of SQLite inside Alma: when that copy closes the file, Alma loses its locks on it and the database can break. Open it with node:sqlite, which Alma serves through its own connection, or from a separate process.";

let guarded: string | null = null;

/** Called before the first plugin runs. `file` is chat_threads.db. */
export function guardChatDatabase(file: string, Database: SharedDatabaseConstructor): void {
    if (guarded !== null) {
        guarded = file;
        return;
    }
    guarded = file;
    const isChatDatabase = (location: unknown): boolean => {
        const asked = fileOf(location);
        return asked !== null && guarded !== null && sameFile(asked, guarded);
    };

    const sqlite = nodeSqlite();
    if (sqlite) {
        const { DatabaseSync, backup } = sqlite;
        sqlite.DatabaseSync = new Proxy(DatabaseSync, {
            construct(target, args: unknown[], newTarget) {
                if (!isChatDatabase(args[0])) return Reflect.construct(target, args, newTarget);
                return new SharedDatabaseSync(Database, fileOf(args[0]) as string, (args[1] as OpenOptions | undefined) ?? {});
            },
        });
        if (backup) {
            sqlite.backup = (source, to, ...rest) => {
                const out = fileOf(to);
                return source instanceof SharedDatabaseSync && out ? source.backupTo(out) : backup(source, to, ...rest);
            };
        }
        Module.syncBuiltinESMExports();
    }

    // better-sqlite3 and sqlite3 of a plugin's own: both export Database and
    // Statement from a native addon.
    const dlopen = process.dlopen;
    process.dlopen = function (this: unknown, module: object, ...rest: unknown[]) {
        Reflect.apply(dlopen, process, [module, ...rest]);
        const exported = (module as { exports?: { Database?: unknown; Statement?: unknown } }).exports;
        if (typeof exported?.Database !== 'function' || typeof exported.Statement !== 'function') return;
        exported.Database = new Proxy(exported.Database as new (...args: unknown[]) => object, {
            construct(target, args: unknown[], newTarget) {
                if (isChatDatabase(args[0])) throw new Error(REFUSED);
                return Reflect.construct(target, args, newTarget);
            },
        });
    } as typeof process.dlopen;
}
