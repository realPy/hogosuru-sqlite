// The worker holding the database. The page sends [id, operation, arguments...]
// and receives [id, "ok" or "error", text, value]. A text is a table: rows end
// with \x1e, and their fields with \x1f (see internal/wire).
import { t as init } from "./sqlite3.js";

const ready = init({ locateFile: (name) => new URL(name, import.meta.url).href });
let sqlite3, capi, wasm;
let db = null, modified = false;
// What the grid shows: the rows of a query, or a table read little by little.
let source = null;

const MAX_ROWS = 500000; // kept from a query
const MAX_CELL = 300; // characters of a value shown in the grid

const escape = (s) => String(s).replace(/[\x10\x1e\x1f]/g, (c) => "\x10" + { "\x10": "p", "\x1e": "r", "\x1f": "u" }[c]);
const table = (rows) => rows.map((r) => r.map((f) => escape(f) + "\x1f").join("") + "\x1e").join("");
const quote = (name) => '"' + name.replaceAll('"', '""') + '"';

class Failure extends Error {
  constructor(message, offset = -1) { super(message); this.offset = offset; }
}
const fail = (offset = -1) => { throw new Failure(capi.sqlite3_errmsg(db.pointer), offset); };

// Values are kept with their kind: n(ull), i(nteger), r(eal), t(ext), b(lob).
const kindOf = (type) => "?irtbn"[type];
const readRow = (st, n) => {
  const values = new Array(n);
  let kinds = "";
  for (let i = 0; i < n; i++) {
    const kind = kindOf(capi.sqlite3_column_type(st, i));
    kinds += kind;
    values[i] = kind === "n" ? null : capi.sqlite3_column_js(st, i);
  }
  return { kinds, values };
};
const real = (v) => Number.isInteger(v) && Math.abs(v) < 1e15 ? v.toFixed(1) : String(v);
const hex = (bytes) => Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
const show = (kind, v) => {
  switch (kind) {
    case "n": return "NULL";
    case "r": return real(v);
    case "b": return v.length + (v.length === 1 ? " byte" : " bytes");
    case "t": return v.length > MAX_CELL ? v.slice(0, MAX_CELL) + "…" : v;
  }
  return String(v);
};

const bind = (st, values) => {
  values.forEach((v, i) => {
    let rc;
    if (v === null) rc = capi.sqlite3_bind_null(st, i + 1);
    else if (typeof v === "bigint") rc = capi.sqlite3_bind_int64(st, i + 1, v);
    else if (typeof v === "number") rc = Number.isInteger(v) ? capi.sqlite3_bind_int64(st, i + 1, BigInt(v)) : capi.sqlite3_bind_double(st, i + 1, v);
    else if (v instanceof Real) rc = capi.sqlite3_bind_double(st, i + 1, v.value);
    else if (typeof v === "string") rc = capi.sqlite3_bind_text(st, i + 1, v, -1, capi.SQLITE_TRANSIENT);
    else rc = capi.sqlite3_bind_blob(st, i + 1, v, v.byteLength, capi.SQLITE_TRANSIENT);
    if (rc) fail();
  });
};
class Real { constructor(v) { this.value = v; } }
// A value read, to be given back with the same type.
const again = (row, i) => (row.kinds[i] === "r" ? new Real(row.values[i]) : row.values[i]);

// each runs one statement and calls f for each row.
const each = (sql, values, f) => {
  let statement;
  try { statement = db.prepare(sql); } catch { fail(); }
  const st = statement.pointer;
  try {
    bind(st, values);
    const n = capi.sqlite3_column_count(st);
    let rc;
    while ((rc = capi.sqlite3_step(st)) === capi.SQLITE_ROW) if (f(readRow(st, n)) === false) return;
    if (rc !== capi.SQLITE_DONE) fail();
  } finally { statement.finalize(); }
};
const all = (sql, values = []) => { const rows = []; each(sql, values, (r) => { rows.push(r); }); return rows; };

// The worker cannot receive a message while SQLite works. The page gives an
// address that it revokes to stop: reading it, which is synchronous here, fails.
const stoppable = (url, f) => {
  let last = performance.now(), stopped = false;
  const check = () => {
    if (performance.now() - last < 150) return 0;
    try {
      const x = new XMLHttpRequest();
      x.open("GET", url, false);
      x.send();
    } catch { stopped = true; }
    last = performance.now();
    return stopped ? 1 : 0;
  };
  if (url) capi.sqlite3_progress_handler(db.pointer, 5000, check, 0);
  try { return f(); } catch (e) {
    if (stopped) throw new Failure("Stopped");
    throw e;
  } finally { if (url) capi.sqlite3_progress_handler(db.pointer, 0, 0, 0); }
};

const status = () => [modified ? 1 : 0, capi.sqlite3_get_autocommit(db.pointer) ? 0 : 1];

const ops = {
  async open(file) {
    let bytes = null, wal = false;
    if (file) {
      bytes = new Uint8Array(await file.arrayBuffer());
      const magic = new TextDecoder().decode(bytes.subarray(0, 16));
      if (bytes.length && magic !== "SQLite format 3\0") throw new Failure("This file is not a SQLite database, or it is encrypted.");
      // In WAL mode, SQLite wants a second file, that memory does not have.
      if (bytes.length && (bytes[18] === 2 || bytes[19] === 2)) { bytes[18] = bytes[19] = 1; wal = true; }
    }
    const next = new sqlite3.oo1.DB(":memory:", "c");
    try {
      if (bytes?.length) {
        const p = wasm.allocFromTypedArray(bytes);
        const rc = capi.sqlite3_deserialize(next.pointer, "main", p, bytes.length, bytes.length,
          capi.SQLITE_DESERIALIZE_FREEONCLOSE | capi.SQLITE_DESERIALIZE_RESIZEABLE);
        next.checkRc(rc);
        next.selectValue("SELECT count(*) FROM sqlite_schema"); // is it readable?
      }
    } catch (e) { next.close(); throw new Failure("This database cannot be read: " + e.message); }
    db?.close();
    db = next;
    modified = false;
    source = null;
    return table([[wal ? 1 : 0]]);
  },

  async sample() {
    await ops.open(null);
    db.exec(sampleSQL);
    return table([[0]]);
  },

  schema() {
    const rows = [["state", ...status()]];
    const list = all("SELECT name, type, wr FROM pragma_table_list WHERE schema = 'main' AND name NOT LIKE 'sqlite\\_%' ESCAPE '\\' ORDER BY type = 'view', name COLLATE NOCASE");
    for (const { values: [name, type, wr] } of list) {
      if (type === "shadow") continue;
      rows.push(["table", name, type, wr]);
      try {
        for (const { values: c } of all("SELECT name, type, \"notnull\", coalesce(dflt_value, ''), pk, hidden FROM pragma_table_xinfo(?)", [name])) rows.push(["column", ...c]);
      } catch (e) { rows.push(["broken", e.message]); } // a view on a table that is gone
      for (const { values: x } of all("SELECT name, \"unique\" FROM pragma_index_list(?) WHERE origin = 'c'", [name])) {
        const cols = all("SELECT coalesce(name, 'expression') FROM pragma_index_info(?)", [x[0]]).map((r) => r.values[0]);
        rows.push(["index", x[0], x[1], cols.join(", ")]);
      }
      for (const { values: x } of all("SELECT name FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ?", [name])) rows.push(["trigger", x[0]]);
    }
    return table(rows);
  },

  definition(name) {
    return table([[all("SELECT group_concat(sql || ';', char(10)) FROM sqlite_schema WHERE tbl_name = ? AND sql IS NOT NULL", [name])[0].values[0] ?? ""]]);
  },

  // run executes all the statements. The rows of the last one having some are kept.
  run(sql, url) {
    const started = performance.now(), before = capi.sqlite3_total_changes64(db.pointer);
    let count = 0, result = null, truncated = false;
    const scope = wasm.scopedAllocPush();
    try {
      const [start, size] = wasm.scopedAllocCString(sql, true), end = start + size;
      const ppStmt = wasm.scopedAlloc(8), ppTail = ppStmt + 4;
      const at = (p) => new TextDecoder().decode(wasm.heap8u().slice(start, p)).length; // in the text of the page
      stoppable(url, () => {
        for (let p = start; p < end;) {
          wasm.pokePtr([ppStmt, ppTail], 0);
          const rc = capi.sqlite3_prepare_v3(db.pointer, p, end - p, 0, ppStmt, ppTail);
          const offset = (first) => { const o = capi.sqlite3_error_offset(db.pointer); return at(o >= 0 ? p + o : first); };
          if (rc) {
            const lead = /^(\s|--[^\n]*\n|\/\*[^]*?\*\/)*/.exec(new TextDecoder().decode(wasm.heap8u().slice(p, end)))[0];
            fail(offset(p + new TextEncoder().encode(lead).length));
          }
          const st = wasm.peekPtr(ppStmt), next = wasm.peekPtr(ppTail);
          if (!st) { if (next <= p) break; p = next; continue; } // a comment
          try {
            count++;
            if (!capi.sqlite3_stmt_readonly(st)) modified = true;
            const n = capi.sqlite3_column_count(st), rows = [];
            if (n) { result = { columns: Array.from({ length: n }, (_, i) => capi.sqlite3_column_name(st, i)), rows }; truncated = false; }
            let step;
            while ((step = capi.sqlite3_step(st)) === capi.SQLITE_ROW) {
              if (rows.length === MAX_ROWS) { truncated = true; break; }
              rows.push(readRow(st, n));
            }
            if (step !== capi.SQLITE_ROW && step !== capi.SQLITE_DONE) {
              const e = capi.sqlite3_errmsg(db.pointer);
              const lead = /^(\s|--[^\n]*\n|\/\*[^]*?\*\/)*/.exec(new TextDecoder().decode(wasm.heap8u().slice(p, next)))[0];
              throw new Failure(e, at(p + new TextEncoder().encode(lead).length));
            }
          } finally { capi.sqlite3_finalize(st); }
          p = next;
        }
      });
    } finally { wasm.scopedAllocPop(scope); }
    if (result) source = { rows: result.rows, columns: result.columns, total: result.rows.length };
    const changes = Number(capi.sqlite3_total_changes64(db.pointer) - before);
    return table([
      [count, changes, (performance.now() - started).toFixed(1), result ? result.rows.length : -1, truncated ? 1 : 0, ...status()],
      ...(result ? result.columns.map((c) => [c]) : []),
    ]);
  },

  // browse shows a table or a view.
  browse(name, order, descending, filter, url) {
    const started = performance.now();
    const columns = all("SELECT name, type, \"notnull\", coalesce(dflt_value, ''), pk, hidden FROM pragma_table_xinfo(?)", [name])
      .map(({ values: [name, type, notnull, value, pk, hidden] }) => ({ name, type, notnull, value, pk, generated: hidden > 1, hidden: hidden === 1 }))
      .filter((c) => !c.hidden);
    const info = all("SELECT type, wr FROM pragma_table_list WHERE schema = 'main' AND name = ?", [name])[0];
    if (!info) throw new Failure("There is no table " + name);
    const [type, wr] = info.values;
    // What designates a row, to change it.
    let key = [];
    if (type === "table" && !wr) {
      const taken = columns.map((c) => c.name.toLowerCase());
      const id = ["rowid", "_rowid_", "oid"].find((n) => !taken.includes(n));
      if (id) key = [id];
    } else if (type === "table") key = columns.filter((c) => c.pk).sort((a, b) => a.pk - b.pk).map((c) => quote(c.name));
    const values = filter ? ["%" + filter.replace(/[\\%_]/g, "\\$&") + "%"] : [];
    const where = filter ? " WHERE " + columns.map((c) => `CAST(${quote(c.name)} AS TEXT) LIKE ?1 ESCAPE '\\'`).join(" OR ") : "";
    const sort = [...(order ? [quote(order) + (descending === "1" ? " DESC" : "")] : []), ...key];
    const next = {
      table: name, columns: columns.map((c) => c.name), info: columns, key, values, keys: new Map(),
      from: ` FROM main.${quote(name)}${where}`, order: sort.length ? " ORDER BY " + sort.join(", ") : "",
    };
    next.total = Number(stoppable(url, () => all("SELECT count(*)" + next.from, values))[0].values[0]);
    source = next;
    return table([
      [next.total, (performance.now() - started).toFixed(1), key.length ? 1 : 0, ...status()],
      ...columns.map((c) => [c.name, c.type, c.notnull, c.value, c.pk, c.generated ? 1 : 0]),
    ]);
  },

  rows(from, count) {
    if (!source) return "";
    const list = source.rows ? source.rows.slice(from, from + count) : page(from, count);
    return table(list.map((r) => r.values.map((v, i) => r.kinds[i] + show(r.kinds[i], v))));
  },

  // cell gives a whole value: its text, or the first bytes of a blob with all of
  // it to save.
  cell(row, column) {
    const r = source.rows ? source.rows[row] : one(row, column);
    const i = source.rows ? column : 0;
    const kind = r.kinds[i], v = r.values[i];
    if (kind === "b") return [table([[kind, hex(v.subarray(0, 2048)) + (v.length > 2048 ? "…" : ""), v.length]]), new Blob([v])];
    return table([[kind, kind === "n" ? "" : kind === "r" ? real(v) : v, 0]]);
  },

  set(row, column, isNull, text) {
    const name = source.info[column].name;
    change(`UPDATE main.${quote(source.table)} SET ${quote(name)} = ? WHERE ${same()}`, [isNull ? null : typed(source.info[column].type, text), ...keyOf(row)]);
    return table([status()]);
  },

  remove(row) {
    change(`DELETE FROM main.${quote(source.table)} WHERE ${same()}`, keyOf(row));
    return table([status()]);
  },

  // insert adds a row: name, null or not, text... The columns left out have their
  // default value.
  insert(...fields) {
    const names = [], values = [];
    for (let i = 0; i < fields.length; i += 3) {
      const c = source.info.find((c) => c.name === fields[i]);
      names.push(quote(c.name));
      values.push(fields[i + 1] ? null : typed(c.type, fields[i + 2]));
    }
    change(`INSERT INTO main.${quote(source.table)} ` + (names.length ? `(${names.join(", ")}) VALUES (${names.map(() => "?").join(", ")})` : "DEFAULT VALUES"), values);
    return table([status()]);
  },

  save() {
    if (!capi.sqlite3_get_autocommit(db.pointer)) throw new Failure("A transaction is open: COMMIT or ROLLBACK it before saving.");
    return ["", new Blob([capi.sqlite3_js_db_export(db.pointer)], { type: "application/vnd.sqlite3" })];
  },
  saved() { modified = false; return table([status()]); },

  // export writes everything the grid shows, not only what is loaded.
  export(format) {
    const parts = [], names = [...source.columns];
    const rows = (f) => source.rows ? source.rows.forEach(f)
      : each(`SELECT ${source.columns.map(quote).join(", ")}${source.from}${source.order}`, source.values, (r) => { f(r); });
    if (format === "csv") {
      const field = (s) => /[",\r\n]/.test(s) ? '"' + s.replaceAll('"', '""') + '"' : s;
      const text = (k, v) => k === "n" ? "" : k === "b" ? hex(v) : k === "r" ? real(v) : v === "" ? '""' : field(String(v));
      parts.push(names.map(field).join(",") + "\r\n");
      rows((r) => { parts.push(r.values.map((v, i) => text(r.kinds[i], v)).join(",") + "\r\n"); });
    } else {
      // Two columns may have the same name.
      const seen = new Map();
      const keys = names.map((n) => { const k = seen.get(n) ?? 0; seen.set(n, k + 1); return JSON.stringify(k ? `${n}_${k + 1}` : n); });
      const text = (k, v) => k === "i" ? String(v) : k === "b" ? JSON.stringify(hex(v)) : k === "r" && !Number.isFinite(v) ? "null" : JSON.stringify(v);
      let first = true;
      parts.push("[");
      rows((r) => { parts.push((first ? "\n" : ",\n") + "{" + r.values.map((v, i) => keys[i] + ":" + text(r.kinds[i], v)).join(",") + "}"); first = false; });
      parts.push("\n]\n");
    }
    return ["", new Blob(parts, { type: format === "csv" ? "text/csv" : "application/json" })];
  },
};

// page reads rows of a table, and remembers their keys.
const page = (from, count) => {
  const k = source.key.length;
  const sql = `SELECT ${[...source.key, ...source.columns.map(quote)].join(", ")}${source.from}${source.order} LIMIT ${count} OFFSET ${from}`;
  return all(sql, source.values).map((r, i) => {
    source.keys.set(from + i, source.key.map((_, j) => again(r, j)));
    return { kinds: r.kinds.slice(k), values: r.values.slice(k) };
  });
};
const same = () => source.key.map((k) => k + " IS ?").join(" AND ");
const keyOf = (row) => {
  const key = source.keys?.get(row);
  if (!key?.length) throw new Failure("This row cannot be changed.");
  return key;
};
const one = (row, column) => {
  const name = quote(source.columns[column]);
  const r = source.key.length
    ? all(`SELECT ${name} FROM main.${quote(source.table)} WHERE ${same()}`, keyOf(row))[0]
    : all(`SELECT ${name}${source.from}${source.order} LIMIT 1 OFFSET ${row}`, source.values)[0];
  if (!r) throw new Failure("This row is not there anymore.");
  return r;
};
// change must touch exactly one row.
const change = (sql, values) => {
  all(sql, values);
  if (capi.sqlite3_changes(db.pointer) !== 1) throw new Failure("Nothing was changed: this row is not there anymore.");
  modified = true;
};

// typed gives to a text typed by the user the type that its column prefers.
const typed = (declared, text) => {
  const t = declared.toUpperCase();
  const isText = !t.includes("INT") && /CHAR|CLOB|TEXT/.test(t);
  if (isText) return text;
  const s = text.trim();
  if (/^[+-]?\d+$/.test(s)) {
    const n = BigInt(s);
    return n >= -(2n ** 63n) && n < 2n ** 63n ? n : new Real(Number(s));
  }
  if (/^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(s)) return new Real(Number(s));
  return text;
};

const sampleSQL = `
CREATE TABLE artist (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, country TEXT);
CREATE TABLE album (
  id INTEGER PRIMARY KEY,
  artist_id INTEGER NOT NULL REFERENCES artist(id),
  title TEXT NOT NULL,
  year INTEGER,
  rating REAL DEFAULT 0
);
CREATE INDEX album_artist ON album(artist_id);
CREATE TABLE listening (id INTEGER PRIMARY KEY, album_id INTEGER NOT NULL REFERENCES album(id), at TEXT NOT NULL, minutes INTEGER NOT NULL);
CREATE VIEW top_album AS
  SELECT artist.name AS artist, album.title, sum(minutes) AS minutes
  FROM listening JOIN album ON album.id = album_id JOIN artist ON artist.id = artist_id
  GROUP BY album.id ORDER BY 3 DESC;
INSERT INTO artist VALUES (1,'Nina Simone','United States'),(2,'Miles Davis','United States'),(3,'Barbara','France'),(4,'Cesária Évora','Cape Verde'),(5,'Fela Kuti','Nigeria');
INSERT INTO album VALUES (1,1,'Pastel Blues',1965,4.8),(2,1,'Wild Is the Wind',1966,4.7),(3,2,'Kind of Blue',1959,5),(4,2,'Bitches Brew',1970,4.5),
  (5,3,'L''Aigle noir',1970,4.6),(6,4,'Miss Perfumado',1992,4.7),(7,5,'Zombie',1976,4.9),(8,5,'Expensive Shit',1975,NULL);
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
INSERT INTO listening SELECT i, 1 + (i * 7919) % 8, datetime('2026-01-01', '+' || (i * 97) || ' minutes'), 3 + (i * 31) % 50 FROM n;
`;

onmessage = async ({ data: [id, op, ...args] }) => {
  try {
    if (!sqlite3) { sqlite3 = await ready; ({ capi, wasm } = sqlite3); }
    if (!db) await ops.open.call(ops, null);
    const r = await ops[op](...args), [text, value] = Array.isArray(r) ? r : [r, null];
    postMessage([id, "ok", text, value]);
  } catch (e) {
    postMessage([id, "error", e.message, e.offset ?? -1]);
  }
};
