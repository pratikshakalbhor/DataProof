-- Migration 003: Hybrid Document Registration V2 (DataProofRegistryV2)
-- Additive / backward-compatible: preserves all existing V1 documents and columns.

ALTER TABLE documents
    ADD COLUMN IF NOT EXISTS registry_version   VARCHAR(8)  NOT NULL DEFAULT 'v1',
    ADD COLUMN IF NOT EXISTS chain_id           BIGINT      NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS contract_address   VARCHAR(42) DEFAULT '',
    ADD COLUMN IF NOT EXISTS proof_id           VARCHAR(66) DEFAULT '',
    ADD COLUMN IF NOT EXISTS registrant_address VARCHAR(42) DEFAULT '',
    ADD COLUMN IF NOT EXISTS registration_mode  VARCHAR(32) NOT NULL DEFAULT 'personal',
    ADD COLUMN IF NOT EXISTS certificate_id     VARCHAR(128) DEFAULT '',
    ADD COLUMN IF NOT EXISTS recipient_address  VARCHAR(42) DEFAULT '',
    ADD COLUMN IF NOT EXISTS issuer_active      BOOLEAN     NOT NULL DEFAULT TRUE;

-- Safely widen status check constraint to support V2 & Phase 1/2 states
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.table_constraints
        WHERE table_name = 'documents' AND constraint_name = 'chk_status'
    ) THEN
        ALTER TABLE documents DROP CONSTRAINT chk_status;
    END IF;
    ALTER TABLE documents ADD CONSTRAINT chk_status CHECK (
        status IN (
            'pending','valid','VALID','tampered','TAMPERED','archived','ARCHIVED',
            'revoked','REVOKED','unverified','UNVERIFIED','hash_mismatch','HASH_MISMATCH',
            'not_registered','NOT_REGISTERED','SECURE','failed','registration_failed',
            'REGISTRATION_FAILED','network_unavailable','NETWORK_UNAVAILABLE',
            'issuer_inactive','ISSUER_INACTIVE','verified','VERIFIED'
        )
    );
END $$;

-- Scope V2 proof uniqueness by chain_id + contract_address + proof_id
DROP INDEX IF EXISTS idx_documents_v2_proof_id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_v2_proof_id
    ON documents(chain_id, LOWER(contract_address), proof_id)
    WHERE proof_id IS NOT NULL AND proof_id <> '';

-- Prevent transaction reuse per chain while allowing empty/pending tx_hash
DROP INDEX IF EXISTS idx_documents_unique_tx_hash;
CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_unique_tx_hash
    ON documents(chain_id, LOWER(tx_hash))
    WHERE tx_hash IS NOT NULL AND tx_hash <> '' AND tx_hash <> 'pending';

-- Backfill registration_mode only where verified semantics exist.
-- V1/V2 code sets is_issuer_cert=true for institutional issuance; this is the only case
-- we can establish without guessing. Rows with is_issuer_cert=false remain 'personal' (default).
UPDATE documents
SET registration_mode = 'institutional'
WHERE is_issuer_cert = TRUE
  AND COALESCE(registration_mode, 'personal') = 'personal';

-- Prevent concurrent duplicate uploads per wallet + hash + registration_mode
CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_wallet_hash_mode
    ON documents(LOWER(wallet_address), LOWER(REPLACE(original_hash, '0x', '')), COALESCE(registration_mode, 'personal'))
    WHERE is_archived = FALSE;

CREATE INDEX IF NOT EXISTS idx_documents_registry_version ON documents(registry_version);
CREATE INDEX IF NOT EXISTS idx_documents_registration_mode ON documents(registration_mode);
