-- Migration 001: Initial schema for DataProof PostgreSQL migration
-- Replaces MongoDB collections: files, auth_nonces, auth_sessions,
-- notifications, audit_logs, tamper_logs

-- ── users ──
-- Tracks unique wallet addresses that have authenticated.
-- Replaces implicit user tracking from auth_nonces/auth_sessions.
CREATE TABLE IF NOT EXISTS users (
    id              SERIAL PRIMARY KEY,
    wallet_address  VARCHAR(42) NOT NULL UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ── documents ──
-- Replaces MongoDB `files` collection.
-- fileId (e.g. FILE-1234567890) is preserved as natural key for API compatibility.
CREATE TABLE IF NOT EXISTS documents (
    id                SERIAL PRIMARY KEY,
    file_id           VARCHAR(64) NOT NULL UNIQUE,
    public_id         VARCHAR(64),
    filename          VARCHAR(255) NOT NULL,
    file_extension    VARCHAR(16),
    original_hash     VARCHAR(66) NOT NULL,  -- SHA-256 hex, may include 0x prefix
    encrypted_url     TEXT,
    ipfs_cid          VARCHAR(255),
    file_size         BIGINT,
    mime_type         VARCHAR(128),
    backup_path       TEXT,
    vault_path        TEXT,
    tampered_path     TEXT,
    tampered_cid      VARCHAR(255),
    extracted_text    TEXT,
    tampered_text     TEXT,
    wallet_address    VARCHAR(42) NOT NULL,
    tx_hash           VARCHAR(66),
    block_number      BIGINT DEFAULT 0,
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    is_revoked        BOOLEAN NOT NULL DEFAULT FALSE,
    is_archived       BOOLEAN NOT NULL DEFAULT FALSE,
    archived_at       TIMESTAMPTZ,
    visibility        VARCHAR(16) NOT NULL DEFAULT 'private',
    shared_with       TEXT[] NOT NULL DEFAULT '{}',
    expiry_date       TIMESTAMPTZ,
    version           INTEGER NOT NULL DEFAULT 1,
    uploaded_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    verified_at       TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    -- On-chain verification fields (cached from blockchain)
    chain_status      VARCHAR(32),
    chain_owner       VARCHAR(42),
    chain_signer      VARCHAR(42),
    chain_timestamp   BIGINT DEFAULT 0,
    chain_ipfs_cid    VARCHAR(255),
    chain_block_number BIGINT DEFAULT 0,
    chain_block_hash  VARCHAR(66),
    chain_tx_hash     VARCHAR(66),
    chain_verified_at TIMESTAMPTZ,
    chain_error       TEXT,

    -- Issuer / authenticity fields
    is_issuer_cert    BOOLEAN NOT NULL DEFAULT FALSE,
    issuer_address    VARCHAR(42),
    issuer_name       VARCHAR(255),
    self_registered   BOOLEAN NOT NULL DEFAULT TRUE,

    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_status CHECK (status IN ('pending','valid','VALID','tampered','TAMPERED','archived','ARCHIVED','revoked','REVOKED','unverified','UNVERIFIED','hash_mismatch','HASH_MISMATCH','not_registered','NOT_REGISTERED','SECURE')),
    CONSTRAINT chk_visibility CHECK (visibility IN ('private','public','shared')),
    CONSTRAINT chk_wallet_address CHECK (wallet_address ~ '^0x[0-9a-fA-F]{40}$')
);

-- ── document_versions ──
-- Replaces embedded `Versions` array in MongoDB files collection.
-- Normalized 1:N relationship with documents.
CREATE TABLE IF NOT EXISTS document_versions (
    id              SERIAL PRIMARY KEY,
    document_id     INTEGER NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    version         INTEGER NOT NULL,
    hash            VARCHAR(66) NOT NULL,
    timestamp       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    storage_path    TEXT,
    tx_hash         VARCHAR(66),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT uq_document_version UNIQUE (document_id, version)
);

-- ── auth_nonces ──
-- Replaces MongoDB `auth_nonces` collection.
-- Single-use EIP-4361 nonces with expiration.
CREATE TABLE IF NOT EXISTS auth_nonces (
    id          SERIAL PRIMARY KEY,
    address     VARCHAR(42) NOT NULL,
    nonce       VARCHAR(66) NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_address CHECK (address ~ '^0x[0-9a-fA-F]{40}$')
);

-- ── auth_sessions ──
-- Replaces MongoDB `auth_sessions` collection.
-- JWT session tracking with token hash for revocation.
CREATE TABLE IF NOT EXISTS auth_sessions (
    id          SERIAL PRIMARY KEY,
    address     VARCHAR(42) NOT NULL,
    token_hash  VARCHAR(64) NOT NULL,  -- SHA-256 hex of JWT
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    chain_id    BIGINT NOT NULL DEFAULT 0,

    CONSTRAINT chk_session_address CHECK (address ~ '^0x[0-9a-fA-F]{40}$')
);

-- ── notifications ──
-- Replaces MongoDB `notifications` collection.
CREATE TABLE IF NOT EXISTS notifications (
    id          SERIAL PRIMARY KEY,
    user_wallet VARCHAR(42) NOT NULL,
    message     TEXT NOT NULL,
    notif_type  VARCHAR(32) NOT NULL DEFAULT 'info',
    file_id     VARCHAR(64),
    read        BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_notif_type CHECK (notif_type IN ('success','error','warning','info'))
);

-- ── audit_logs ──
-- Replaces MongoDB `audit_logs` collection.
-- Immutable audit trail for forensic events.
CREATE TABLE IF NOT EXISTS audit_logs (
    id            SERIAL PRIMARY KEY,
    log_id        VARCHAR(64) NOT NULL UNIQUE,
    file_id       VARCHAR(64),
    file_name     VARCHAR(255),
    wallet_address VARCHAR(42),
    event_type    VARCHAR(64) NOT NULL,
    tx_hash       VARCHAR(66),
    block_number  BIGINT DEFAULT 0,
    timestamp     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    details       TEXT,

    CONSTRAINT chk_audit_address CHECK (wallet_address IS NULL OR wallet_address ~ '^0x[0-9a-fA-F]{40}$')
);

-- ── verification_history ──
-- Replaces MongoDB `tamper_logs` collection.
-- Records verification outcomes including tamper detection.
CREATE TABLE IF NOT EXISTS verification_history (
    id              SERIAL PRIMARY KEY,
    document_id     INTEGER REFERENCES documents(id) ON DELETE SET NULL,
    file_id         VARCHAR(64),
    filename        VARCHAR(255),
    wallet_address  VARCHAR(42),
    original_hash   VARCHAR(66),
    tampered_hash   VARCHAR(66),
    original_size   BIGINT DEFAULT 0,
    tampered_size   BIGINT DEFAULT 0,
    detected_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    chain_state     VARCHAR(32),
    diff_data       JSONB,
    is_tampered     BOOLEAN NOT NULL DEFAULT FALSE,

    CONSTRAINT chk_verif_address CHECK (wallet_address IS NULL OR wallet_address ~ '^0x[0-9a-fA-F]{40}$')
);

-- ── Indexes ──
CREATE INDEX IF NOT EXISTS idx_documents_wallet_address ON documents(wallet_address);
CREATE INDEX IF NOT EXISTS idx_documents_original_hash ON documents(original_hash);
CREATE INDEX IF NOT EXISTS idx_documents_tx_hash ON documents(tx_hash);
CREATE INDEX IF NOT EXISTS idx_documents_is_archived ON documents(is_archived);
CREATE INDEX IF NOT EXISTS idx_documents_status ON documents(status);
CREATE INDEX IF NOT EXISTS idx_documents_is_revoked ON documents(is_revoked);
CREATE INDEX IF NOT EXISTS idx_documents_uploaded_at ON documents(uploaded_at DESC);
CREATE INDEX IF NOT EXISTS idx_documents_wallet_archived ON documents(wallet_address, is_archived);
CREATE INDEX IF NOT EXISTS idx_documents_file_id ON documents(file_id);

CREATE INDEX IF NOT EXISTS idx_document_versions_document_id ON document_versions(document_id);

CREATE INDEX IF NOT EXISTS idx_auth_nonces_address ON auth_nonces(address);
CREATE INDEX IF NOT EXISTS idx_auth_nonces_expires_at ON auth_nonces(expires_at);
CREATE INDEX IF NOT EXISTS idx_auth_nonces_address_consumed ON auth_nonces(address, consumed);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_address ON auth_sessions(address);
CREATE INDEX IF NOT EXISTS idx_auth_sessions_expires_at ON auth_sessions(expires_at);
CREATE INDEX IF NOT EXISTS idx_auth_sessions_token_hash ON auth_sessions(token_hash);

CREATE INDEX IF NOT EXISTS idx_notifications_user_wallet ON notifications(user_wallet);
CREATE INDEX IF NOT EXISTS idx_notifications_read ON notifications(user_wallet, read);
CREATE INDEX IF NOT EXISTS idx_notifications_created_at ON notifications(created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_wallet_address ON audit_logs(wallet_address);
CREATE INDEX IF NOT EXISTS idx_audit_logs_timestamp ON audit_logs(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_file_id ON audit_logs(file_id);

CREATE INDEX IF NOT EXISTS idx_verification_history_wallet ON verification_history(wallet_address);
CREATE INDEX IF NOT EXISTS idx_verification_history_detected_at ON verification_history(detected_at DESC);
CREATE INDEX IF NOT EXISTS idx_verification_history_document_id ON verification_history(document_id);