# DataProof — Forensic Document Integrity System

## Batch Registration (Merkle Tree) — Advanced Feature

### Architecture
- Smart contract: `hardhat-test/contracts/MerkleBatchRegistry.sol` (new, additive; existing `FileRegistry`/`CryptoVault` untouched).
- Uses a self-contained OpenZeppelin-compatible `MerkleProof` library (pair sorting by byte value, keccak256).
- Authorized issuers only (owner is first issuer; `addIssuer`/`removeIssuer`).

### Hashing distinction
- Document fingerprint = SHA-256 of raw file bytes — computed off-chain (browser `window.crypto.subtle.digest("SHA-256", …)` or Go `crypto/sha256`).
- Merkle tree hashing = keccak256 (Solidity-native). Leaf = `keccak256(abi.encode(docHash, certId, issuer, batchId, chainId, this))`.
- Frontend (`frontend/src/utils/merkle.js`) and Solidity produce identical leaves/roots for identical inputs (verified by shared test vectors in `hardhat-test/test/merkle-batch.test.ts`).

### Backend endpoints (authenticated issuer)
- `POST /api/batches/prepare` — record pending batch + documents (with proofs) in PostgreSQL.
- `POST /api/batches/confirm-tx` — independently validate receipt + on-chain root/issuer/docCount; mark verified. Never trusts client txHash alone.
- `GET /api/batches`, `GET /api/batches/:batchId`, `GET /api/batches/verify/:batchId/:docHash`.
- `POST /api/batches/:batchId/revoke`, `POST /api/batches/:batchId/certificates/:docHash/revoke`.

### Database migration
- Apply in order (idempotent, no drops): `go-backend/migrations/001_initial_schema.sql`, `002_batch_schema.sql`, `003_registry_v2_schema.sql`.
- Safe command: `cd go-backend && go run ./cmd/migrate` (uses `DATABASE_URL`).
- Production: take a verified DB backup/snapshot before applying; then apply migrations and restart. See `DEPLOYMENT_AND_RECOVERY.md`.

### Privacy (client-side hashing)
- `window.crypto.subtle.digest("SHA-256", fileBytes)` computes SHA-256 from exact original file bytes.
- Private verification mode: only the hash + optional reference are sent; raw file bytes, extracted text, and filename are never transmitted.
- Forensic mode (existing): explicit document submission for original vs modified comparison, Recovery Hub, encrypted modified storage.

### Limitations
- Merkle batch registration requires an authorized issuer account on-chain.
- On-chain verification requires RPC availability (`RPC_URL`).
- Private verification cannot detect tampering unless compared against a known original record.
- Batch sizes > 1000 not yet benchmarked on the laptop environment.