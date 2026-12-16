CREATE TABLE IF NOT EXISTS installed (
    id TEXT PRIMARY KEY,
    source TEXT NOT NULL CHECK (source IN ('builtin', 'local')),
    manifest TEXT NOT NULL,
    page TEXT NOT NULL,
    digest TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    state TEXT NOT NULL DEFAULT '{}',
    placement TEXT NOT NULL DEFAULT '{}'
) WITHOUT ROWID;
