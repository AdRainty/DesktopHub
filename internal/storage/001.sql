CREATE TABLE activity(id INTEGER PRIMARY KEY, stamp TEXT NOT NULL DEFAULT (datetime('now','localtime')), event TEXT NOT NULL, detail TEXT NOT NULL);
CREATE TABLE state(name TEXT PRIMARY KEY, value TEXT NOT NULL);
