#!/bin/sh
# Makes testdata/fixture.db: WAL mode, big integers, blobs, odd names, a table
# without rowid and an index.
set -e
cd "$(dirname "$0")/testdata"
rm -f fixture.db fixture.db-wal fixture.db-shm
sqlite3 fixture.db <<'SQL' >/dev/null
PRAGMA journal_mode = WAL;
CREATE TABLE "odd ""name" (id INTEGER PRIMARY KEY, "a b" TEXT, big INTEGER, r REAL, data BLOB, any);
INSERT INTO "odd ""name" VALUES (1, 'été ☃', 9223372036854775807, 1.0, x'00ff10', NULL), (2, '', -5, 0.1, NULL, 'x'), (3, char(16, 30, 31, 10), 0, NULL, zeroblob(3000), 2.5);
CREATE TABLE pair (a TEXT, b INTEGER, v TEXT, PRIMARY KEY (a, b)) WITHOUT ROWID;
INSERT INTO pair VALUES ('x', 1, 'one'), ('x', 2, 'two'), ('y', 1, 'three');
CREATE TABLE many (id INTEGER PRIMARY KEY, label TEXT NOT NULL, n INTEGER);
WITH RECURSIVE s(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM s WHERE i < 20000) INSERT INTO many SELECT i, 'row ' || i, i % 100 FROM s;
CREATE INDEX many_n ON many(n);
CREATE VIEW few AS SELECT * FROM many WHERE id <= 3;
PRAGMA wal_checkpoint(TRUNCATE);
SQL
rm -f fixture.db-wal fixture.db-shm
