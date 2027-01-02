-- One database per machine. Chat tables are the first records. Later config can move here.
-- This is the schema of a new database. Older ones get there step by step, with upgrades in db.go.

-- A session id is only unique within its workspace, so chats have their own id.
CREATE TABLE IF NOT EXISTS chats (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    workspace TEXT NOT NULL,
    model TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    ended_at TEXT,
    outcome TEXT,
    reason TEXT,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cached_tokens INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0,
    -- When the user archived the session, or NULL. Archived sessions are not listed with the others.
    archived_at TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS chats_session ON chats (workspace, session_id);

CREATE INDEX IF NOT EXISTS chats_recent ON chats (workspace, started_at DESC);

-- Transcript appended by the loop, including tool results.
CREATE TABLE IF NOT EXISTS messages (
    id INTEGER PRIMARY KEY,
    chat_id TEXT NOT NULL REFERENCES chats(id),
    seq INTEGER NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL DEFAULT '',
    tool_call_id TEXT,
    name TEXT,
    tool_calls_json TEXT CHECK (tool_calls_json IS NULL OR json_valid(tool_calls_json)),
    created_at TEXT NOT NULL,
    -- Where the pictures of the message are, without their content.
    images_json TEXT CHECK (images_json IS NULL OR json_valid(images_json)),
    UNIQUE (chat_id, seq)
);

-- One model call. request_json is the context actually sent.
CREATE TABLE IF NOT EXISTS turns (
    id INTEGER PRIMARY KEY,
    chat_id TEXT NOT NULL REFERENCES chats(id),
    seq INTEGER NOT NULL,
    request_json TEXT NOT NULL CHECK (json_valid(request_json)),
    response_json TEXT NOT NULL CHECK (json_valid(response_json)),
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cached_tokens INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    prefix_hash TEXT NOT NULL DEFAULT '',
    estimated_input_tokens INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    UNIQUE (chat_id, seq)
);

CREATE TABLE IF NOT EXISTS tool_calls (
    id INTEGER PRIMARY KEY,
    chat_id TEXT NOT NULL REFERENCES chats(id),
    turn_id INTEGER REFERENCES turns(id),
    name TEXT NOT NULL,
    phase TEXT NOT NULL DEFAULT '',
    arguments_json TEXT NOT NULL CHECK (json_valid(arguments_json)),
    result TEXT NOT NULL DEFAULT '',
    ok INTEGER NOT NULL,
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

-- Loop facts other than a message or a turn. Kinds are state, compact, loop, verify, goal, and context.
CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY,
    chat_id TEXT NOT NULL REFERENCES chats(id),
    seq INTEGER NOT NULL,
    kind TEXT NOT NULL,
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    created_at TEXT NOT NULL,
    UNIQUE (chat_id, seq)
);

-- Application logs and Go errors tied to a chat session.
CREATE TABLE IF NOT EXISTS logs (
    id INTEGER PRIMARY KEY,
    chat_id TEXT NOT NULL REFERENCES chats(id),
    seq INTEGER NOT NULL,
    level TEXT NOT NULL DEFAULT 'info',
    message TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    UNIQUE (chat_id, seq)
);

-- Git worktrees that muxon made for sessions. The workspace of such a session is the folder of its worktree.
CREATE TABLE IF NOT EXISTS worktrees (
    -- Where the session works. It is below root if the project is a part of a repository.
    folder TEXT PRIMARY KEY,
    root TEXT NOT NULL,
    -- The folder of the project that the session belongs to.
    project TEXT NOT NULL,
    branch TEXT NOT NULL,
    -- The commit that the branch started at.
    commit_id TEXT NOT NULL,
    -- 1 if trust in the project holds here too, because both had the same trust-related files.
    trusted INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    -- When the setup command had its turn, or NULL.
    setup_at TEXT
);

CREATE INDEX IF NOT EXISTS worktrees_project ON worktrees (project);

-- Folders that muxon made for sessions without a project. Each belongs to the session that works in it.
CREATE TABLE IF NOT EXISTS chat_folders (
    folder TEXT PRIMARY KEY,
    -- The folder that all of them are in. The sessions are listed for it, like those of a project.
    parent TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS chat_folders_parent ON chat_folders (parent);

-- Files that the model showed to the user, or that the user added. The files are elsewhere.
CREATE TABLE IF NOT EXISTS documents (
    id TEXT PRIMARY KEY,
    -- The folder of the project. All its sessions share its documents.
    project TEXT NOT NULL,
    -- The file, relative to the folder that a session works in, with slashes.
    path TEXT NOT NULL,
    -- Where the session that showed it last worked: the project or one of its worktrees.
    workspace TEXT NOT NULL,
    -- The name and the folder that the user gave it. The folder is not one on disk.
    title TEXT NOT NULL DEFAULT '',
    folder TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (project, path)
);

-- Folders for documents, also the empty ones.
CREATE TABLE IF NOT EXISTS document_folders (
    project TEXT NOT NULL,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (project, name)
);

-- Projects whose sessions from before version 7 were searched for documents.
CREATE TABLE IF NOT EXISTS document_projects (
    project TEXT PRIMARY KEY,
    imported_at TEXT NOT NULL
);

-- How a mock-up was when the copy in a workspace and the one of the project were last the same.
CREATE TABLE IF NOT EXISTS mockup_copies (
    workspace TEXT NOT NULL,
    name TEXT NOT NULL,
    digest TEXT NOT NULL,
    PRIMARY KEY (workspace, name)
);
