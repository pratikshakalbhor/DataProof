-- Migration 002: Merkle Tree Batch Registration & Verification
-- Additive / non-destructive: creates new tables only; no existing tables
-- or columns are altered, dropped, or reset. Existing documents and data
-- are fully preserved.

-- ── certificate_batches ──
-- One row per registered Merkle batch. Tracks the on-chain root, issuer,
-- document count, registration timestamp, confirmation and revocation state.
CREATE TABLE IF NOT EXISTS certificate_batches (
    id                SERIAL PRIMARY KEY,
    batch_id          VARCHAR(66) NOT NULL UNIQUE,     -- 0x-prefixed bytes32 hex
    root_hash         VARCHAR(66) NOT NULL,            -- 0x-prefixed bytes32 Merkle root
    issuer_address    VARCHAR(42) NOT NULL,            -- registering authorized issuer
    doc_count         INTEGER NOT NULL DEFAULT 0,
    chain_status      VARCHAR(32) NOT NULL DEFAULT 'pending', -- pending/verified/unverified
    tx_hash           VARCHAR(66),                     -- registration transaction hash
    block_number      BIGINT DEFAULT 0,
    revoked           BOOLEAN NOT NULL DEFAULT FALSE,  -- whole-batch revocation
    revoked_at        TIMESTAMPTZ,
    revoked_by        VARCHAR(42),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_batch_status CHECK (chain_status IN ('pending','verified','unverified','failed')),
    CONSTRAINT chk_issuer_address CHECK (issuer_address ~ '^0x[0-9a-fA-F]{40}$'),
    CONSTRAINT chk_batch_id CHECK (batch_id ~ '^0x[0-9a-fA-F]{64}$'),
    CONSTRAINT chk_root_hash CHECK (root_hash ~ '^0x[0-9a-fA-F]{64}$')
);

-- ── batch_documents ──
-- One row per document inside a batch. Stores the document fingerprint,
-- certificate identifier, issuer, and the individual Merkle proof so the
-- frontend/backend can retrieve and verify membership off-chain or on-chain.
CREATE TABLE IF NOT EXISTS batch_documents (
    id                SERIAL PRIMARY KEY,
    batch_id          VARCHAR(66) NOT NULL REFERENCES certificate_batches(batch_id) ON DELETE CASCADE,
    doc_hash          VARCHAR(66) NOT NULL,            -- SHA-256 of document bytes (0x hex)
    cert_id           VARCHAR(255) NOT NULL,           -- unique certificate identifier
    issuer_address    VARCHAR(42) NOT NULL,
    merkle_proof      JSONB NOT NULL DEFAULT '[]'::jsonb, -- array of 0x-prefixed bytes32 siblings
    leaf_hash         VARCHAR(66),                     -- keccak256 leaf (computed off-chain)
    revoked           BOOLEAN NOT NULL DEFAULT FALSE,  -- individual certificate revocation
    revoked_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_doc_hash CHECK (doc_hash ~ '^0x[0-9a-fA-F]{64}$'),
    CONSTRAINT chk_leaf_hash CHECK (leaf_hash IS NULL OR leaf_hash ~ '^0x[0-9a-fA-F]{64}$'),
    CONSTRAINT uq_batch_doc UNIQUE (batch_id, doc_hash)
);

-- ── Indexes ──
CREATE INDEX IF NOT EXISTS idx_certificate_batches_issuer ON certificate_batches(issuer_address);
CREATE INDEX IF NOT EXISTS idx_certificate_batches_status ON certificate_batches(chain_status);
CREATE INDEX IF NOT EXISTS idx_certificate_batches_revoked ON certificate_batches(revoked);
CREATE INDEX IF NOT EXISTS idx_certificate_batches_created_at ON certificate_batches(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_certificate_batches_tx_hash ON certificate_batches(tx_hash);

CREATE INDEX IF NOT EXISTS idx_batch_documents_batch_id ON batch_documents(batch_id);
CREATE INDEX IF NOT EXISTS idx_batch_documents_doc_hash ON batch_documents(doc_hash);
CREATE INDEX IF NOT EXISTS idx_batch_documents_cert_id ON batch_documents(cert_id);
CREATE INDEX IF NOT EXISTS idx_batch_documents_revoked ON batch_documents(revoked);
CREATE INDEX IF NOT EXISTS idx_batch_documents_batch_revoked ON batch_documents(batch_id, revoked);
