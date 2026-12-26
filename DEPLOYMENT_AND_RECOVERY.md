# DataProof Deployment & Recovery Guide

## 1. Environment Separation (Sepolia vs Local Hardhat)

- **Active Sepolia Configuration**: `frontend/.env` and `go-backend/.env` (`CHAIN_ID=11155111`, `PORT=5001`, `REACT_APP_API_URL=http://localhost:5001/api`, `CRYPTO_VAULT_ADDRESS=0xB2882DB1A3eDe3342D277A6E3399afDE83150075`, `REGISTRY_V2_ADDRESS=0x7D602A51d6c352EDe159c1B432B4e3afEA8458DC`, deployed at Sepolia block `12415297`).
- **Local Database**: `127.0.0.1:5433` (`dataproof_dev`). Local development strictly rejects remote/Neon databases unless `ALLOW_REMOTE_DB_IN_DEV=true`. Production mode strictly rejects localhost databases.
- **Local Hardhat Configuration**: Preserved separately in `frontend/.env.hardhat` and `go-backend/.env.hardhat` (`CHAIN_ID=31337`, `RPC_URL=http://localhost:8545`).
- **Startup Validation**: Both backend (`config.Validate()` + `utils.ValidateBlockchainStartup()`) and frontend (`validateStartupConfig()` + `validateBackendNetworkSync()`) verify chain ID and contract address alignment on startup.

## 2. V2 Contract Deployment & Verification

1. Deploy `DataProofRegistryV2` to Sepolia (when ready):
   ```powershell
   cd hardhat-test
   npx hardhat run scripts/deploy-registry-v2.ts --network sepolia
   ```
2. Verify deployment read-only:
   ```powershell
   $env:REGISTRY_V2_ADDRESS="0x..."
   npx hardhat run scripts/verify-registry-v2.ts --network sepolia
   ```
3. Set `REACT_APP_REGISTRY_V2_ADDRESS` in `frontend/.env` and `REGISTRY_V2_ADDRESS` in `go-backend/.env`.

## 2. Hybrid V1 + V2 Architecture

- **V1 (`CryptoVault`)**: Preserved for legacy document verification and owner-authorized sealing.
- **V2 (`DataProofRegistryV2`)**: Enables permissionless personal self-registration (`registerPersonalDocument`) for every wallet alongside owner-approved institutional issuance (`issueInstitutionalCertificate`).
- **Database Migrations**: Apply in order:
  1. `go-backend/migrations/001_initial_schema.sql`
  2. `go-backend/migrations/002_batch_schema.sql`
  3. `go-backend/migrations/003_registry_v2_schema.sql` (additive, preserves all V1 rows)

## 3. Interrupted Transaction Recovery

- When MetaMask broadcasts a transaction, the frontend immediately persists `txHash` as `PENDING` via `POST /api/seal` and `localStorage` (`dp_pending_seal`) before waiting for confirmation.
- On refresh or RPC timeout, `Upload.jsx` restores the pending state and offers **Check On-Chain Status** (read-only receipt + contract read) or manual **Retry Blockchain Seal** without creating duplicate DB rows or auto-resubmitting transactions.
