import { ethers } from 'ethers';

// ─── Contract & Network Config ───────────────────────────────────────
// Note: Create React App / Webpack DefinePlugin only inlines static
// `process.env.REACT_APP_*` expressions at build time. Never guard with
// `typeof process !== 'undefined'` or use dynamic bracket `process.env[key]`.
export const getContractConfig = () => ({
  cryptoVaultAddress: (process.env.REACT_APP_CRYPTO_VAULT_ADDRESS || '').trim(),
  fileRegistryAddress: (process.env.REACT_APP_FILE_REGISTRY_ADDRESS || process.env.REACT_APP_CONTRACT_ADDRESS || '').trim(),
  merkleBatchRegistryAddress: (process.env.REACT_APP_MERKLE_BATCH_REGISTRY_ADDRESS || '').trim(),
  registryV2Address: (process.env.REACT_APP_REGISTRY_V2_ADDRESS || '').trim(),
});

export const getNetworkConfig = () => {
  const rawChainId = String(process.env.REACT_APP_CHAIN_ID || '11155111').trim();
  const chainIdDecimal = rawChainId.startsWith('0x')
    ? parseInt(rawChainId, 16)
    : parseInt(rawChainId, 10) || 11155111;

  if (chainIdDecimal === 31337) {
    return {
      chainIdDecimal: 31337,
      chainIdHex: '0x7a69',
      name: 'Hardhat Localhost (31337)',
      shortName: 'Hardhat Local',
      explorerBaseUrl: null,
      rpcUrl: 'http://127.0.0.1:8545',
    };
  }

  return {
    chainIdDecimal: 11155111,
    chainIdHex: '0xaa36a7',
    name: 'Ethereum Sepolia Testnet',
    shortName: 'Sepolia',
    explorerBaseUrl: 'https://sepolia.etherscan.io',
    rpcUrl: 'https://rpc.sepolia.org',
  };
};

// ─── Startup Configuration Validation ────────────────────────────────
export const validateStartupConfig = () => {
  const net = getNetworkConfig();
  const { cryptoVaultAddress, registryV2Address } = getContractConfig();
  const issues = [];

  if (!cryptoVaultAddress) {
    issues.push('REACT_APP_CRYPTO_VAULT_ADDRESS is not set');
  } else if (!/^0x[a-fA-F0-9]{40}$/.test(cryptoVaultAddress)) {
    issues.push(`REACT_APP_CRYPTO_VAULT_ADDRESS is invalid: ${cryptoVaultAddress}`);
  } else if (
    net.chainIdDecimal === 11155111 &&
    cryptoVaultAddress.toLowerCase() === '0xe7f1725e7734ce288f8367e1bb143e90bb3f0512'
  ) {
    issues.push('REACT_APP_CRYPTO_VAULT_ADDRESS points to local Hardhat deployment while REACT_APP_CHAIN_ID is 11155111 (Sepolia)');
  }

  if (registryV2Address && !/^0x[a-fA-F0-9]{40}$/.test(registryV2Address)) {
    issues.push(`REACT_APP_REGISTRY_V2_ADDRESS is invalid: ${registryV2Address}`);
  }

  const rawApiUrl = (process.env.REACT_APP_API_URL || '').trim();
  if (process.env.NODE_ENV === 'production') {
    if (!rawApiUrl) {
      issues.push('REACT_APP_API_URL is not set for production build');
    } else if (/^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/i.test(rawApiUrl)) {
      issues.push(`REACT_APP_API_URL cannot point to localhost in production: ${rawApiUrl}`);
    }
  }

  return { valid: issues.length === 0, issues, network: net, cryptoVaultAddress, registryV2Address };
};

export const validateBackendNetworkSync = async (apiBaseUrl) => {
  try {
    const configuredApi = (apiBaseUrl || process.env.REACT_APP_API_URL || (process.env.NODE_ENV === 'production' ? '' : 'http://localhost:5001')).trim();
    if (!configuredApi) return { synced: true, skipped: true };
    const base = configuredApi.replace(/\/api\/?$/, '');
    const res = await fetch(`${base}/health`);
    if (!res.ok) return { synced: true, skipped: true };
    const data = await res.json();
    const feNet = getNetworkConfig();
    const feAddr = (getContractConfig().cryptoVaultAddress || '').toLowerCase();
    const beChainId = Number(data.chainId || 0);
    const beAddr = String(data.cryptoVaultAddress || '').toLowerCase();

    if (beChainId && beChainId !== feNet.chainIdDecimal) {
      return {
        synced: false,
        reason: `Network mismatch: frontend is configured for chainId ${feNet.chainIdDecimal} (${feNet.name}), but backend is configured for chainId ${beChainId} (${data.network || 'unknown'}).`,
      };
    }
    if (beAddr && feAddr && beAddr !== feAddr) {
      return {
        synced: false,
        reason: `Contract mismatch: frontend CryptoVault (${feAddr}) differs from backend CryptoVault (${beAddr}).`,
      };
    }
    return { synced: true, chainId: beChainId || feNet.chainIdDecimal, network: data.network || feNet.name };
  } catch {
    return { synced: true, skipped: true };
  }
};

// ─── ABIs — extracted from compiled contracts ─────────────────────────
export const FILE_REGISTRY_ABI = [
  'function registerFile(string calldata fileHash, string calldata ipfsCID) external',
  'function registerIssuerCertificate(string calldata fileHash, string calldata ipfsCID, address _issuer) external',
  'function verifyFile(string calldata fileHash) external view returns (bool valid, address owner, string memory ipfsCID, address signer, uint256 timestamp, bool isIssuerCert, address issuerAddress)',
  'function fileExists(string calldata fileHash) external view returns (bool)',
  'function getOwnerFiles(address user) external view returns (string[] memory)',
  'function revokeFile(string calldata fileHash) external',
  'function addIssuer(address _issuer) external',
  'function removeIssuer(address _issuer) external',
  'function getOwner() external view returns (address)',
  'function isAuthorizedIssuer(address _addr) external view returns (bool)',
  'event FileRegistered(string fileHash, address owner, string ipfsCID, address signer, uint256 timestamp, bool isIssuerCert, address issuer)',
  'event FileRevoked(string indexed fileHash, address revokedBy, uint256 timestamp)',
  'event IssuerAuthorized(address indexed issuer, address indexed authorizedBy)',
  'event IssuerRevoked(address indexed issuer, address indexed authorizedBy)',
];

// CryptoVault.sol ABI
export const CRYPTO_VAULT_ABI = [
  'function sealFile(string calldata _fileId, string calldata _filename, string calldata _fileHash, string calldata _ipfsCID, string calldata _encryptedHash, string calldata _mongoDbRef, string calldata _cloudinaryUrl, uint256 _fileSize) external',
  'function sealIssuerCertificate(string calldata _fileId, string calldata _filename, string calldata _fileHash, string calldata _ipfsCID, string calldata _encryptedHash, string calldata _mongoDbRef, string calldata _cloudinaryUrl, uint256 _fileSize, address _issuer) external',
  'function verifyFile(string memory _fileId, string memory _currentHash) public returns (bool isMatch)',
  'function quickVerify(string memory _fileId, string memory _currentHash) public view returns (bool)',
  'function revokeFile(string memory _fileId) public',
  'function getFile(string memory _fileId) public view returns (string, string, string, string, uint256, uint256, address, bool, bool, address)',
  'function getOwnerFiles(address _owner) public view returns (string[] memory)',
  'function getStats() public view returns (uint256, uint256, uint256, uint256, uint256)',
  'function getOwner() public view returns (address)',
  'function owner() public view returns (address)',
  'function addIssuer(address _issuer) public',
  'function removeIssuer(address _issuer) public',
  'function addUploader(address _uploader) public',
  'function removeUploader(address _uploader) public',
  'function isAuthorizedIssuer(address _addr) public view returns (bool)',
  'function isAuthorizedUploader(address _addr) public view returns (bool)',
  'function authorizedUploaders(address _addr) public view returns (bool)',
  'function authorizedIssuers(address _addr) public view returns (bool)',
  'event FileSealed(string indexed fileId, string filename, string fileHash, address owner, uint256 timestamp, bool isIssuerCert, address issuer)',
  'event FileVerified(string indexed fileId, bool isMatch, address verifiedBy, uint256 timestamp)',
  'event TamperDetected(string indexed fileId, string expectedHash, string receivedHash, uint256 timestamp)',
  'event FileRevoked(string indexed fileId, address revokedBy, uint256 timestamp)',
];

export const REGISTRY_V2_ABI = [
  'function registerPersonalDocument(bytes32 docHash, string calldata fileId, string calldata ipfsCID, uint256 fileSize) external returns (bytes32 proofId)',
  'function issueInstitutionalCertificate(bytes32 docHash, string calldata fileId, string calldata ipfsCID, uint256 fileSize, address recipient, string calldata certificateId) external returns (bytes32 proofId)',
  'function revokeProof(bytes32 proofId) external',
  'function verifyProof(bytes32 proofId) external view returns (bool exists, bytes32 docHash, address registrant, address issuer, uint8 mode, bool revoked, bool issuerActive, uint256 timestamp, string memory fileId, string memory ipfsCID)',
  'function getProofByFileId(string calldata fileId) external view returns (bytes32 proofId, bytes32 docHash, address registrant, address issuer, uint8 mode, bool revoked, bool issuerActive, uint256 timestamp, string memory ipfsCID)',
  'function getProofByFileIdAndRegistrant(string calldata fileId, address registrant, uint8 mode) external view returns (bytes32 proofId, bytes32 docHash, address recRegistrant, address issuer, uint8 recMode, bool revoked, bool issuerActive, uint256 timestamp, string memory ipfsCID)',
  'function computeProofId(bytes32 docHash, address registrant, uint8 mode) external pure returns (bytes32)',
  'function isApprovedIssuer(address account) external view returns (bool)',
  'function issuerEpoch(address account) external view returns (uint256)',
  'function getOwner() external view returns (address)',
  'event DocumentRegistered(bytes32 indexed proofId, bytes32 indexed docHash, address indexed registrant, address issuer, uint8 mode, string fileId, string ipfsCID, uint256 fileSize, uint256 timestamp)',
  'event ProofRevoked(bytes32 indexed proofId, address indexed revokedBy, uint256 timestamp)',
];

// MerkleBatchRegistry.sol ABI
export const MERKLE_BATCH_REGISTRY_ABI = [
  'function registerBatch(bytes32 batchId, bytes32 merkleRoot, bytes32[] docHashes, string[] certIds, address[] issuers) external',
  'function verifyCertificate(bytes32 batchId, bytes32 docHash, string certId, address issuer, bytes32[] proof) external view returns (bool valid, bool member, bool revoked)',
  'function batchExists(bytes32 batchId) external view returns (bool registered, bool active)',
  'function getBatch(bytes32 batchId) external view returns (bytes32, bytes32, address, uint256, uint256, bool, bool)',
  'function getCertificate(bytes32 batchId, bytes32 docHash) external view returns (bytes32, bytes32, string, address, bool)',
  'function revokeBatch(bytes32 batchId) external',
  'function revokeCertificate(bytes32 batchId, bytes32 docHash) external',
  'function addIssuer(address _issuer) external',
  'function removeIssuer(address _issuer) external',
  'function getOwner() external view returns (address)',
  'function isAuthorizedIssuer(address _addr) external view returns (bool)',
  'event BatchRegistered(bytes32 indexed batchId, bytes32 indexed merkleRoot, address indexed issuer, uint256 timestamp, uint256 docCount)',
  'event BatchRevoked(bytes32 indexed batchId, address indexed revokedBy, uint256 timestamp)',
  'event CertificateRevoked(bytes32 indexed batchId, bytes32 indexed docHash, address indexed revokedBy, uint256 timestamp)',
  'event IssuerAuthorized(address indexed issuer, address indexed authorizedBy)',
  'event IssuerRevoked(address indexed issuer, address indexed authorizedBy)',
];

export const getTxUrl = (txHash, chainId) => {
  if (!txHash || !String(txHash).startsWith('0x')) return null;
  const net = getNetworkConfig();
  if (chainId && Number(chainId) === 31337) return null;
  if (!chainId && net.chainIdDecimal === 31337) return null;
  const base = net.explorerBaseUrl || 'https://sepolia.etherscan.io';
  return `${base}/tx/${txHash}`;
};

// Gas buffer helper (exported for regression tests). +25% by default.
export const applyGasBuffer = (estimated, numerator = 125n, denominator = 100n) => {
  // eslint-disable-next-line no-undef
  const est = typeof estimated === 'bigint' ? estimated : BigInt(estimated.toString());
  if (denominator === 0n) throw new Error('Invalid gas buffer denominator');
  return (est * numerator) / denominator;
};

export const getAddressUrl = (address, chainId) => {
  if (!address || !String(address).startsWith('0x')) return null;
  const net = getNetworkConfig();
  if (chainId && Number(chainId) === 31337) return null;
  if (!chainId && net.chainIdDecimal === 31337) return null;
  const base = net.explorerBaseUrl || 'https://sepolia.etherscan.io';
  return `${base}/address/${address}`;
};

// ─── Verification States ─────────────────────────────────────────────
export const VERIFICATION_STATE = {
  VERIFIED:            'VERIFIED',
  HASH_MISMATCH:       'HASH_MISMATCH',
  REVOKED:             'REVOKED',
  ISSUER_INACTIVE:     'ISSUER_INACTIVE',
  NOT_REGISTERED:      'NOT_REGISTERED',
  PENDING:             'PENDING',
  UNVERIFIED:          'UNVERIFIED',
  NETWORK_UNAVAILABLE: 'NETWORK_UNAVAILABLE',
  REGISTRATION_FAILED: 'REGISTRATION_FAILED',
};

export const VERIFICATION_LABELS = {
  VERIFIED:            'Blockchain Verified',
  SELF_REGISTERED:     'Self-Registered',
  INSTITUTION_VERIFIED:'Institution Verified',
  HASH_MISMATCH:       'Modified Document',
  TAMPERED:            'Modified Document',
  NOT_REGISTERED:      'Not Registered',
  PENDING:             'Pending Confirmation',
  NETWORK_UNAVAILABLE: 'Verification Unavailable',
  REGISTRATION_FAILED: 'Registration Failed',
  REVOKED:             'Revoked',
  ISSUER_INACTIVE:     'Issuer Inactive',
  UNVERIFIED:          'Verification Unavailable',
};

export const resolveVerificationLabel = (state, registrationMode = '', isIssuerCert = false) => {
  if (state === VERIFICATION_STATE.VERIFIED) {
    if (registrationMode === 'institutional' || isIssuerCert) {
      return VERIFICATION_LABELS.INSTITUTION_VERIFIED;
    }
    if (registrationMode === 'personal') {
      return VERIFICATION_LABELS.SELF_REGISTERED;
    }
    return VERIFICATION_LABELS.VERIFIED;
  }
  return VERIFICATION_LABELS[state] || state;
};

export const BLOCKCHAIN_ERROR = {
  WALLET_NOT_FOUND:      'WALLET_NOT_FOUND',
  WRONG_NETWORK:         'WRONG_NETWORK',
  WALLET_REJECTED:       'WALLET_REJECTED',
  UNAUTHORIZED_WALLET:   'UNAUTHORIZED_WALLET',
  CONTRACT_NOT_DEPLOYED: 'CONTRACT_NOT_DEPLOYED',
  ABI_MISMATCH:          'ABI_MISMATCH',
  ALREADY_SEALED:        'ALREADY_SEALED',
  TX_FAILED:             'TX_FAILED',
  RPC_UNAVAILABLE:       'RPC_UNAVAILABLE',
  VERIFICATION_FAILED:   'VERIFICATION_FAILED',
  INVALID_INPUT:         'INVALID_INPUT',
};

export const createBlockchainError = (code, message, cause = null, extra = {}) => {
  const err = new Error(message);
  err.code = code;
  if (cause) err.cause = cause;
  Object.assign(err, extra);
  return err;
};

export const isUserRejectedError = (err) => {
  if (!err) return false;
  if (err.code === 4001 || err.code === 'ACTION_REJECTED') return true;
  if (err?.info?.error?.code === 4001) return true;
  const msg = String(err.message || err.shortMessage || '').toLowerCase();
  return msg.includes('user rejected') || msg.includes('user denied') || msg.includes('rejected the request');
};

export const isRpcOrNetworkError = (err) => {
  if (!err) return false;
  if (isUserRejectedError(err)) return false;
  const code = err.code || err?.info?.error?.code;
  if (['NETWORK_ERROR', 'TIMEOUT', 'SERVER_ERROR', -32603, -32005, -32002].includes(code)) {
    return true;
  }
  const msg = String(err.message || err.shortMessage || '').toLowerCase();
  // Contract revert reasons are NOT RPC errors
  if (err.reason || msg.includes('execution reverted') || msg.includes('file not found') || msg.includes('not authorized')) {
    return false;
  }
  return (
    msg.includes('failed to fetch') ||
    msg.includes('network error') ||
    msg.includes('could not detect network') ||
    msg.includes('timeout') ||
    msg.includes('econnrefused') ||
    msg.includes('missing response') ||
    msg.includes('header not found') ||
    msg.includes('rate limit') ||
    msg.includes('502') ||
    msg.includes('503') ||
    msg.includes('504') ||
    msg.includes('429')
  );
};

// ─── Helper: Ensure Configured Network ───────────────────────────────
export const ensureExpectedNetwork = async () => {
  if (typeof window === 'undefined' || !window.ethereum) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_NOT_FOUND, 'MetaMask not found!');
  }

  const net = getNetworkConfig();
  let currentChainId;
  try {
    currentChainId = await window.ethereum.request({ method: 'eth_chainId' });
  } catch (err) {
    if (isUserRejectedError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_REJECTED, 'Wallet connection was rejected.', err);
    }
    throw createBlockchainError(BLOCKCHAIN_ERROR.RPC_UNAVAILABLE, `Failed to query wallet network: ${err.message}`, err);
  }

  if (String(currentChainId).toLowerCase() !== net.chainIdHex.toLowerCase()) {
    try {
      await window.ethereum.request({
        method: 'wallet_switchEthereumChain',
        params: [{ chainId: net.chainIdHex }],
      });
    } catch (switchError) {
      if (isUserRejectedError(switchError)) {
        throw createBlockchainError(
          BLOCKCHAIN_ERROR.WRONG_NETWORK,
          `Please switch MetaMask to ${net.name} (Chain ID ${net.chainIdDecimal}) to proceed.`,
          switchError
        );
      }
      if (switchError?.code === 4902) {
        try {
          await window.ethereum.request({
            method: 'wallet_addEthereumChain',
            params: [{
              chainId: net.chainIdHex,
              chainName: net.name,
              nativeCurrency: { name: 'ETH', symbol: 'ETH', decimals: 18 },
              rpcUrls: [net.rpcUrl],
              ...(net.explorerBaseUrl ? { blockExplorerUrls: [net.explorerBaseUrl] } : {}),
            }],
          });
        } catch (addErr) {
          throw createBlockchainError(
            BLOCKCHAIN_ERROR.WRONG_NETWORK,
            `Failed to add ${net.name} to MetaMask: ${addErr.message}`,
            addErr
          );
        }
      } else {
        throw createBlockchainError(
          BLOCKCHAIN_ERROR.WRONG_NETWORK,
          `Wrong network connected. Expected ${net.name} (Chain ID ${net.chainIdDecimal}).`,
          switchError
        );
      }
    }

    // Re-verify chain ID after switch
    const verifiedChainId = await window.ethereum.request({ method: 'eth_chainId' });
    if (String(verifiedChainId).toLowerCase() !== net.chainIdHex.toLowerCase()) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.WRONG_NETWORK,
        `Wrong network active (${verifiedChainId}). Expected ${net.name} (${net.chainIdHex}).`
      );
    }
  }

  return net;
};

// ─── Helper: Get Contract Instance ───────────────────────────────────
const getContract = async (address, abi, needSigner = false) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_NOT_FOUND, 'MetaMask not found!');
  }
  await ensureExpectedNetwork();
  const provider = new ethers.BrowserProvider(window.ethereum);
  if (needSigner) {
    try {
      const signer = await provider.getSigner();
      return new ethers.Contract(address, abi, signer);
    } catch (err) {
      if (isUserRejectedError(err)) {
        throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_REJECTED, 'MetaMask account access rejected.', err);
      }
      throw createBlockchainError(BLOCKCHAIN_ERROR.RPC_UNAVAILABLE, `Failed to access MetaMask signer: ${err.message}`, err);
    }
  }
  return new ethers.Contract(address, abi, provider);
};

// ─── Error Formatting ────────────────────────────────────────────────
const formatEthersError = (err) => {
  return (
    err?.reason ||
    err?.shortMessage ||
    err?.data?.message ||
    err?.info?.error?.message ||
    err?.message ||
    'Unknown blockchain error'
  );
};

// ─── Contract Bytecode & Selector Verification ───────────────────────
const assertContractHasSelectors = async (contract, requiredSelectors, label) => {
  const runner = contract.runner;
  const provider = runner?.provider || runner;
  const address = contract.target;
  if (!provider?.getCode || !address) return;

  let code = '';
  try {
    code = ((await provider.getCode(address)) || '').toLowerCase();
  } catch (err) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
      `RPC error while verifying contract bytecode at ${address}: ${formatEthersError(err)}`,
      err
    );
  }

  if (!code || code === '0x') {
    const net = getNetworkConfig();
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.CONTRACT_NOT_DEPLOYED,
      `No contract bytecode found at ${address} on ${net.name}. Check REACT_APP_CRYPTO_VAULT_ADDRESS and active network.`
    );
  }

  const missing = requiredSelectors.filter((sel) => !code.includes(sel.replace('0x', '').toLowerCase()));
  if (missing.length > 0) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.ABI_MISMATCH,
      `Deployed contract at ${address} does not match expected CryptoVault ABI (${label}). Missing selector(s): ${missing.join(', ')}.`
    );
  }
};

// ─── Authorization Diagnosis ─────────────────────────────────────────
const checkAuthorizationOnContract = async (contract, walletAddress, isIssuerCert = false) => {
  let owner;
  try {
    owner = await contract.getOwner();
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `RPC unavailable while checking contract owner: ${formatEthersError(err)}`,
        err
      );
    }
    try {
      owner = await contract.owner();
    } catch (innerErr) {
      throw createBlockchainError(
        isRpcOrNetworkError(innerErr) ? BLOCKCHAIN_ERROR.RPC_UNAVAILABLE : BLOCKCHAIN_ERROR.ABI_MISMATCH,
        `Failed to read contract owner: ${formatEthersError(innerErr)}`,
        innerErr
      );
    }
  }

  const isOwner = String(owner).toLowerCase() === String(walletAddress).toLowerCase();

  let isUploader = false;
  try {
    isUploader = await contract.isAuthorizedUploader(walletAddress);
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `RPC unavailable while checking uploader authorization: ${formatEthersError(err)}`,
        err
      );
    }
    try {
      isUploader = await contract.authorizedUploaders(walletAddress);
    } catch (innerErr) {
      throw createBlockchainError(
        isRpcOrNetworkError(innerErr) ? BLOCKCHAIN_ERROR.RPC_UNAVAILABLE : BLOCKCHAIN_ERROR.ABI_MISMATCH,
        `Failed to check uploader authorization: ${formatEthersError(innerErr)}`,
        innerErr
      );
    }
  }

  let isIssuer = false;
  if (isIssuerCert) {
    try {
      isIssuer = await contract.isAuthorizedIssuer(walletAddress);
    } catch (err) {
      if (isRpcOrNetworkError(err)) {
        throw createBlockchainError(
          BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
          `RPC unavailable while checking issuer authorization: ${formatEthersError(err)}`,
          err
        );
      }
      isIssuer = await contract.authorizedIssuers(walletAddress);
    }
  }

  const authorized = isIssuerCert ? (isIssuer || isOwner) : (isUploader || isOwner);
  return {
    authorized,
    isOwner,
    isAuthorizedUploader: Boolean(isUploader),
    isAuthorizedIssuer: Boolean(isIssuer),
    owner,
    wallet: walletAddress,
    contractAddress: contract.target,
  };
};

export const checkUploaderAuthorization = async (walletAddress, isIssuerCert = false) => {
  const { cryptoVaultAddress } = getContractConfig();
  if (!cryptoVaultAddress) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.CONTRACT_NOT_DEPLOYED,
      'CryptoVault smart contract address missing in .env (REACT_APP_CRYPTO_VAULT_ADDRESS).'
    );
  }
  const contract = await getContract(cryptoVaultAddress, CRYPTO_VAULT_ABI, false);
  const requiredSelectors = isIssuerCert
    ? ['0xae340152', '0x31ba1966']
    : ['0x3f2825c6', '0xebb3faeb'];
  await assertContractHasSelectors(contract, requiredSelectors, isIssuerCert ? 'issuer seal' : 'file seal');
  return checkAuthorizationOnContract(contract, walletAddress, isIssuerCert);
};

// ─── Preflight & Main Seal Function ──────────────────────────────────
const preflightSealOnChain = async (contract, signerAddress, fileData) => {
  const {
    fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize, isIssuerCert, issuer,
  } = fileData;

  const requiredSelectors = isIssuerCert && issuer
    ? ['0xae340152', '0x31ba1966'] // sealIssuerCertificate(...), isAuthorizedIssuer(address)
    : ['0x3f2825c6', '0xebb3faeb']; // sealFile(...), isAuthorizedUploader(address)
  await assertContractHasSelectors(
    contract,
    requiredSelectors,
    isIssuerCert && issuer ? 'issuer seal' : 'file seal'
  );

  // Check authorization (never swallows RPC failures)
  const auth = await checkAuthorizationOnContract(contract, signerAddress, Boolean(isIssuerCert && issuer));
  if (!auth.authorized) {
    const roleLabel = isIssuerCert && issuer ? 'authorized issuer' : 'authorized uploader';
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.UNAUTHORIZED_WALLET,
      `Wallet ${signerAddress} is not an ${roleLabel} on CryptoVault (${contract.target}). Contract owner ${auth.owner} must authorize this wallet via addUploader().`,
      null,
      { auth }
    );
  }

  // Check if already sealed on-chain (distinguish "File not found" revert from RPC errors)
  try {
    await contract.getFile(fileId);
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.ALREADY_SEALED,
      `File ID ${fileId} is already sealed on-chain.`
    );
  } catch (e) {
    if (e.code === BLOCKCHAIN_ERROR.ALREADY_SEALED) throw e;
    if (isRpcOrNetworkError(e)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `RPC error while checking existing on-chain record: ${formatEthersError(e)}`,
        e
      );
    }
    // Expected when not found ("File not found"). Continue.
  }

  // Static call to verify exact contract preconditions without spending gas
  try {
    if (isIssuerCert && issuer) {
      await contract.sealIssuerCertificate.staticCall(
        fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize, issuer
      );
    } else {
      await contract.sealFile.staticCall(
        fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize
      );
    }
  } catch (e) {
    if (isRpcOrNetworkError(e)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `RPC error during static preflight: ${formatEthersError(e)}`,
        e
      );
    }
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.TX_FAILED,
      `Blockchain preflight reverted: ${formatEthersError(e)}`,
      e
    );
  }

  return auth;
};

export const sealFileOnBlockchain = async (fileData, options = {}) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_NOT_FOUND, 'MetaMask not installed!');
  }
  const { cryptoVaultAddress } = getContractConfig();
  if (!cryptoVaultAddress) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.CONTRACT_NOT_DEPLOYED,
      'CryptoVault smart contract address missing in .env'
    );
  }

  const fileId        = fileData.fileId || '';
  const filename      = fileData.filename || fileData.fileName || 'unnamed';
  const fileHash      = (fileData.fileHash || fileData.hash || '').replace(/^0x/, '').toLowerCase();
  const ipfsCID       = fileData.ipfsCID || '';
  const encryptedHash = fileData.encryptedHash || '';
  const mongoDbRef    = fileData.mongoDbRef || fileId || '';
  const cloudinaryUrl = fileData.cloudinaryUrl || '';
  const fileSize      = Math.floor(Number(fileData.fileSize || 0));
  const isIssuerCert  = Boolean(fileData.isIssuerCert);
  const issuer        = fileData.issuer || '';

  if (!fileHash || fileHash.length < 16) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'Invalid file hash');
  }
  if (fileSize <= 0) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'File size must be greater than 0');
  }
  if (!fileId) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'File ID is required for blockchain sealing');
  }

  const net = getNetworkConfig();
  const contract = await getContract(cryptoVaultAddress, CRYPTO_VAULT_ABI, true);
  const signerAddress = await contract.runner.getAddress();

  const normalized = {
    fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize, isIssuerCert, issuer,
  };

  // Preflight: checks network, bytecode, authorization, duplicate, staticCall
  await preflightSealOnChain(contract, signerAddress, normalized);

  let tx;
  try {
    if (isIssuerCert && issuer) {
      tx = await contract.sealIssuerCertificate(
        fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef,
        cloudinaryUrl, fileSize, issuer,
        { gasLimit: 800000 }
      );
    } else {
      tx = await contract.sealFile(
        fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef,
        cloudinaryUrl, fileSize,
        { gasLimit: 800000 }
      );
    }
  } catch (err) {
    if (isUserRejectedError(err)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.WALLET_REJECTED,
        'MetaMask transaction was rejected by the user.',
        err
      );
    }
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `RPC error while submitting transaction: ${formatEthersError(err)}`,
        err
      );
    }
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.TX_FAILED,
      `Transaction submission failed: ${formatEthersError(err)}`,
      err
    );
  }

  // Persist pending txHash immediately so refresh/timeout can recover without duplicate registration
  if (typeof options.onTxSubmitted === 'function') {
    try {
      await options.onTxSubmitted(tx.hash, signerAddress);
    } catch (cbErr) {
      console.warn('[blockchain] onTxSubmitted callback failed:', cbErr?.message || cbErr);
    }
  }

  let receipt;
  try {
    receipt = await tx.wait();
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
        `Transaction ${tx.hash} submitted, but confirmation timed out or RPC became unavailable. Check status before retrying.`,
        err,
        { txHash: tx.hash }
      );
    }
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.TX_FAILED,
      `Transaction ${tx.hash} failed during confirmation: ${formatEthersError(err)}`,
      err,
      { txHash: tx.hash }
    );
  }

  if (!receipt || receipt.status !== 1) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.TX_FAILED,
      `Transaction ${tx.hash} reverted on-chain (status ${receipt?.status ?? 'unknown'}).`,
      null,
      { txHash: tx.hash, blockNumber: receipt?.blockNumber || 0 }
    );
  }

  // Independent contract read verification after confirmation
  let verifiedRecord;
  try {
    const readContract = await getContract(cryptoVaultAddress, CRYPTO_VAULT_ABI, false);
    const [fid, , onChainHash, , , uploadedAt, recOwner, isRevoked] = await readContract.getFile(fileId);
    const normalizedOnChain = String(onChainHash || '').replace(/^0x/, '').toLowerCase();
    if (!fid || normalizedOnChain !== fileHash || isRevoked) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.VERIFICATION_FAILED,
        'Independent contract read failed: registered on-chain hash does not match uploaded document hash.',
        null,
        { txHash: receipt.hash, blockNumber: receipt.blockNumber }
      );
    }
    verifiedRecord = {
      onChainHash: normalizedOnChain,
      timestamp: Number(uploadedAt) > 0 ? new Date(Number(uploadedAt) * 1000).toISOString() : new Date().toISOString(),
      owner: recOwner,
    };
  } catch (readErr) {
    if (readErr.code === BLOCKCHAIN_ERROR.VERIFICATION_FAILED) throw readErr;
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.VERIFICATION_FAILED,
      `Transaction confirmed (${receipt.hash}), but independent contract read verification failed: ${formatEthersError(readErr)}`,
      readErr,
      { txHash: receipt.hash, blockNumber: receipt.blockNumber }
    );
  }

  return {
    success:         true,
    txHash:          receipt.hash,
    blockNumber:     receipt.blockNumber,
    gasUsed:         receipt.gasUsed?.toString() || '0',
    isIssuerCert,
    onChainHash:     verifiedRecord.onChainHash,
    timestamp:       verifiedRecord.timestamp,
    owner:           verifiedRecord.owner || signerAddress,
    contractAddress: cryptoVaultAddress,
    network:         net.name,
    chainId:         net.chainIdDecimal,
  };
};

export const checkV2IssuerStatus = async (walletAddress) => {
  const { registryV2Address } = getContractConfig();
  if (!registryV2Address || !walletAddress || typeof window === 'undefined' || !window.ethereum) {
    return { configured: Boolean(registryV2Address), isApprovedIssuer: false, contractAddress: registryV2Address || '' };
  }
  try {
    const contract = await getContract(registryV2Address, REGISTRY_V2_ABI, false);
    const isApproved = await contract.isApprovedIssuer(walletAddress);
    return { configured: true, isApprovedIssuer: Boolean(isApproved), contractAddress: registryV2Address };
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      return { configured: true, isApprovedIssuer: false, rpcError: err.message, contractAddress: registryV2Address };
    }
    return { configured: true, isApprovedIssuer: false, contractAddress: registryV2Address };
  }
};

export const registerDocumentV2OnBlockchain = async (fileData, options = {}) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_NOT_FOUND, 'MetaMask not installed!');
  }
  const { registryV2Address } = getContractConfig();
  if (!registryV2Address) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.CONTRACT_NOT_DEPLOYED,
      'DataProofRegistryV2 contract address missing in .env (REACT_APP_REGISTRY_V2_ADDRESS)'
    );
  }

  const fileId = fileData.fileId || '';
  const rawHash = (fileData.fileHash || fileData.hash || '').replace(/^0x/, '').toLowerCase();
  const docHashBytes32 = '0x' + rawHash;
  const ipfsCID = fileData.ipfsCID || '';
  const fileSize = Math.floor(Number(fileData.fileSize || 0));
  const registrationMode = fileData.registrationMode === 'institutional' ? 'institutional' : 'personal';
  const modeInt = registrationMode === 'institutional' ? 1 : 0;
  const recipient = fileData.recipientAddress || '';
  const certificateId = fileData.certificateId || (registrationMode === 'institutional' ? `CERT-${fileId}` : '');

  if (rawHash.length !== 64) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'Invalid SHA-256 document hash');
  }
  if (fileSize <= 0) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'File size must be greater than 0');
  }
  if (!fileId) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.INVALID_INPUT, 'File ID is required');
  }

  const net = getNetworkConfig();
  const contract = await getContract(registryV2Address, REGISTRY_V2_ABI, true);
  const signerAddress = await contract.runner.getAddress();

  if (registrationMode === 'institutional') {
    let approved = false;
    try {
      approved = await contract.isApprovedIssuer(signerAddress);
    } catch (err) {
      throw createBlockchainError(
        isRpcOrNetworkError(err) ? BLOCKCHAIN_ERROR.RPC_UNAVAILABLE : BLOCKCHAIN_ERROR.ABI_MISMATCH,
        `Failed to verify institutional issuer status: ${formatEthersError(err)}`,
        err
      );
    }
    if (!approved) {
      throw createBlockchainError(
        BLOCKCHAIN_ERROR.UNAUTHORIZED_WALLET,
        `Wallet ${signerAddress} is not an approved institutional issuer on DataProofRegistryV2 (${registryV2Address}).`
      );
    }
  }

  const proofId = await contract.computeProofId(docHashBytes32, signerAddress, modeInt);
  const existing = await contract.verifyProof(proofId);
  if (existing && existing[0] === true) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.ALREADY_SEALED,
      `Duplicate registration: this wallet already registered this document in ${registrationMode} mode.`
    );
  }

  const method = registrationMode === 'institutional' ? 'issueInstitutionalCertificate' : 'registerPersonalDocument';
  const args = registrationMode === 'institutional'
    ? [docHashBytes32, fileId, ipfsCID, fileSize, recipient || signerAddress, certificateId]
    : [docHashBytes32, fileId, ipfsCID, fileSize];

  // Dynamic gas estimation + 25% buffer (integer arithmetic). Do NOT broadcast if estimation fails.
  let gasLimit;
  try {
    const estimated = await contract[method].estimateGas(...args);
    gasLimit = applyGasBuffer(estimated); // +25% buffer, integer arithmetic
  } catch (err) {
    if (isUserRejectedError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_REJECTED, 'MetaMask transaction was rejected by the user.', err);
    }
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.RPC_UNAVAILABLE, `Gas estimation failed (transaction not broadcast): ${formatEthersError(err)}`, err);
    }
    throw createBlockchainError(BLOCKCHAIN_ERROR.TX_FAILED, `Gas estimation failed (transaction not broadcast): ${formatEthersError(err)}`, err);
  }

  let tx;
  try {
    tx = await contract[method](...args, { gasLimit });
  } catch (err) {
    if (isUserRejectedError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_REJECTED, 'MetaMask transaction was rejected by the user.', err);
    }
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.RPC_UNAVAILABLE, `RPC error submitting V2 transaction: ${formatEthersError(err)}`, err);
    }
    throw createBlockchainError(BLOCKCHAIN_ERROR.TX_FAILED, `V2 transaction submission failed: ${formatEthersError(err)}`, err);
  }

  if (typeof options.onTxSubmitted === 'function') {
    try {
      await options.onTxSubmitted(tx.hash, signerAddress, proofId);
    } catch { /* ignore */ }
  }

  let receipt;
  try {
    receipt = await tx.wait();
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      throw createBlockchainError(BLOCKCHAIN_ERROR.RPC_UNAVAILABLE, `V2 tx ${tx.hash} pending confirmation.`, err, { txHash: tx.hash });
    }
    throw createBlockchainError(BLOCKCHAIN_ERROR.TX_FAILED, `V2 tx ${tx.hash} failed: ${formatEthersError(err)}`, err, { txHash: tx.hash });
  }

  if (!receipt || receipt.status !== 1) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.TX_FAILED, `V2 transaction ${tx.hash} reverted on-chain.`, null, { txHash: tx.hash });
  }

  // Independent read-back verification
  const readContract = await getContract(registryV2Address, REGISTRY_V2_ABI, false);
  const [exists, onChainHashBytes, registrant, , modeOut, revoked, issuerActive, ts] = await readContract.verifyProof(proofId);
  const normalizedOnChain = String(onChainHashBytes || '').replace(/^0x/, '').toLowerCase();
  if (!exists || normalizedOnChain !== rawHash || revoked) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.VERIFICATION_FAILED, 'Independent V2 contract read-back failed.');
  }

  return {
    success:          true,
    registryVersion:  'v2',
    registrationMode: Number(modeOut) === 1 ? 'institutional' : 'personal',
    proofId,
    txHash:           receipt.hash,
    blockNumber:      receipt.blockNumber,
    gasUsed:          receipt.gasUsed?.toString() || '0',
    isIssuerCert:     Number(modeOut) === 1,
    issuerActive:     Boolean(issuerActive),
    onChainHash:      normalizedOnChain,
    timestamp:        Number(ts) > 0 ? new Date(Number(ts) * 1000).toISOString() : new Date().toISOString(),
    owner:            registrant || signerAddress,
    contractAddress:  registryV2Address,
    network:          net.name,
    chainId:          net.chainIdDecimal,
  };
};

// ─── Read-Only Receipt Check (for refresh/timeout recovery) ──────────
export const getTransactionReceiptOnChain = async (txHash) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    return { status: 'RPC_UNAVAILABLE', error: 'MetaMask not found' };
  }
  try {
    const provider = new ethers.BrowserProvider(window.ethereum);
    const receipt = await provider.getTransactionReceipt(txHash);
    if (!receipt) {
      return { status: 'PENDING', confirmed: false };
    }
    if (receipt.status === 1) {
      return { status: 'CONFIRMED', confirmed: true, blockNumber: receipt.blockNumber, txHash: receipt.hash };
    }
    return { status: 'FAILED', confirmed: false, blockNumber: receipt.blockNumber, txHash: receipt.hash };
  } catch (err) {
    return { status: 'RPC_UNAVAILABLE', confirmed: false, error: formatEthersError(err) };
  }
};

// ─── Read-Only Verification Helpers (No MetaMask Signing) ────────────
export const verifyFileOnChain = async (fileHash) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'MetaMask not found' };
  }

  if (!fileHash || typeof fileHash !== 'string' || fileHash.trim() === '') {
    return { success: false, valid: false, state: VERIFICATION_STATE.NOT_REGISTERED, error: 'Invalid file hash' };
  }

  try {
    const { fileRegistryAddress } = getContractConfig();
    if (!fileRegistryAddress || fileRegistryAddress === '0xNEW_ADDRESS_HERE') {
      return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'FileRegistry contract address missing' };
    }

    const contract = await getContract(fileRegistryAddress, FILE_REGISTRY_ABI, false);
    const hash = fileHash.replace(/^0x/, '').toLowerCase();

    let exists = false;
    try {
      exists = await contract.fileExists(hash);
    } catch (e) {
      return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: `Blockchain call failed: ${e.message}` };
    }

    if (!exists) {
      return { success: true, valid: false, state: VERIFICATION_STATE.NOT_REGISTERED };
    }

    const [valid, owner, ipfsCID, signer, timestamp, isIssuerCert, issuerAddress] = await contract.verifyFile(hash);

    return {
      success: true,
      valid,
      state: valid ? VERIFICATION_STATE.VERIFIED : VERIFICATION_STATE.HASH_MISMATCH,
      owner,
      ipfsCID,
      signer,
      timestamp: Number(timestamp) > 0 ? new Date(Number(timestamp) * 1000).toISOString() : null,
      isIssuerCert,
      issuerAddress,
      contractAddress: fileRegistryAddress,
    };
  } catch (err) {
    return {
      success: false,
      valid: false,
      state: VERIFICATION_STATE.NETWORK_UNAVAILABLE,
      error: err.message,
    };
  }
};

export const getFileOnChain = async (fileId) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    return { success: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'MetaMask not found' };
  }
  if (!fileId || typeof fileId !== 'string') {
    return { success: false, state: VERIFICATION_STATE.NOT_REGISTERED, error: 'Invalid file ID' };
  }
  try {
    const { cryptoVaultAddress } = getContractConfig();
    if (!cryptoVaultAddress) {
      return { success: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'CryptoVault contract address missing' };
    }
    const contract = await getContract(cryptoVaultAddress, CRYPTO_VAULT_ABI, false);
    const [fid, filename, fileHash, ipfsCID, fileSize, uploadedAt, owner, isRevoked, isIssuerCert, issuerAddress] =
      await contract.getFile(fileId);
    return {
      success: true,
      state: isRevoked ? VERIFICATION_STATE.REVOKED : VERIFICATION_STATE.VERIFIED,
      fileId: fid,
      filename,
      fileHash,
      ipfsCID,
      fileSize: Number(fileSize),
      uploadedAt: Number(uploadedAt) > 0 ? new Date(Number(uploadedAt) * 1000).toISOString() : null,
      owner,
      isRevoked,
      isIssuerCert,
      issuerAddress,
      contractAddress: cryptoVaultAddress,
    };
  } catch (err) {
    if (isRpcOrNetworkError(err)) {
      return { success: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: formatEthersError(err) };
    }
    return { success: false, state: VERIFICATION_STATE.NOT_REGISTERED, error: formatEthersError(err) };
  }
};

// ─── MERKLE BATCH REGISTRY (client-side signing) ──────────────────────
const getMerkleContract = async (needSigner = false) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    throw createBlockchainError(BLOCKCHAIN_ERROR.WALLET_NOT_FOUND, 'MetaMask not found!');
  }
  const { merkleBatchRegistryAddress } = getContractConfig();
  await ensureExpectedNetwork();
  const provider = new ethers.BrowserProvider(window.ethereum);
  if (needSigner) {
    const signer = await provider.getSigner();
    return new ethers.Contract(merkleBatchRegistryAddress, MERKLE_BATCH_REGISTRY_ABI, signer);
  }
  return new ethers.Contract(merkleBatchRegistryAddress, MERKLE_BATCH_REGISTRY_ABI, provider);
};

export const registerBatchOnChain = async (batchId, rootHash, docHashes, certIds, issuers) => {
  if (typeof window === 'undefined' || !window.ethereum) throw new Error('MetaMask not installed!');
  const { merkleBatchRegistryAddress } = getContractConfig();
  if (!merkleBatchRegistryAddress || !ethers.isAddress(merkleBatchRegistryAddress)) {
    throw new Error('MerkleBatchRegistry contract address missing or invalid in .env');
  }
  if (!batchId || !batchId.startsWith('0x') || batchId.length !== 66) {
    throw new Error('Invalid batchId (expect 0x + 64 hex)');
  }
  if (!rootHash || !rootHash.startsWith('0x') || rootHash.length !== 66) {
    throw new Error('Invalid rootHash (expect 0x + 64 hex)');
  }
  if (!Array.isArray(docHashes) || docHashes.length === 0) throw new Error('Batch must contain at least one document');
  if (!Array.isArray(certIds) || certIds.length !== docHashes.length) throw new Error('certIds must match docHashes length');
  if (!Array.isArray(issuers) || issuers.length !== docHashes.length) throw new Error('issuers must match docHashes length');
  for (const h of docHashes) {
    if (typeof h !== 'string' || !/^0x[0-9a-fA-F]{64}$/.test(h)) throw new Error('Invalid docHash in batch (expected bytes32)');
  }
  for (const addr of issuers) {
    if (typeof addr !== 'string' || !ethers.isAddress(addr)) throw new Error('Invalid issuer address in batch');
  }

  const contract = await getMerkleContract(true);
  // Dynamic gas estimation + 25% buffer. Do NOT broadcast if estimation fails.
  let gasLimit;
  try {
    const estimated = await contract.registerBatch.estimateGas(batchId, rootHash, docHashes, certIds, issuers);
    gasLimit = applyGasBuffer(estimated); // +25% buffer, integer arithmetic
  } catch (e) {
    throw createBlockchainError(
      BLOCKCHAIN_ERROR.TX_FAILED,
      `Gas estimation failed (transaction not broadcast): ${formatEthersError(e)}`,
      e
    );
  }
  const tx = await contract.registerBatch(
    batchId, rootHash, docHashes, certIds, issuers,
    { gasLimit }
  );
  const receipt = await tx.wait();

  return {
    success: true,
    txHash: receipt.hash,
    blockNumber: receipt.blockNumber,
    gasUsed: receipt.gasUsed?.toString() || '0',
  };
};

export const verifyCertificateOnChain = async (batchId, docHash, certId, issuer, proof) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'MetaMask not found' };
  }
  const { merkleBatchRegistryAddress } = getContractConfig();
  if (!merkleBatchRegistryAddress) {
    return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: 'MerkleBatchRegistry contract address missing' };
  }
  try {
    const contract = await getMerkleContract(false);
    const [valid, member, revoked] = await contract.verifyCertificate(
      batchId, docHash, certId, issuer, proof
    );
    return { success: true, valid, member, revoked };
  } catch (err) {
    return { success: false, valid: false, state: VERIFICATION_STATE.NETWORK_UNAVAILABLE, error: err.message };
  }
};

export const batchExistsOnChain = async (batchId) => {
  if (typeof window === 'undefined' || !window.ethereum) {
    return { success: false, registered: false, active: false, error: 'MetaMask not found' };
  }
  const { merkleBatchRegistryAddress } = getContractConfig();
  if (!merkleBatchRegistryAddress) {
    return { success: false, registered: false, active: false, error: 'Contract address missing' };
  }
  try {
    const contract = await getMerkleContract(false);
    const [registered, active] = await contract.batchExists(batchId);
    return { success: true, registered, active };
  } catch (err) {
    return { success: false, registered: false, active: false, error: err.message };
  }
};
