import { ethers } from 'ethers';

// ─── Contract config ────────────────────────────────────────
const CRYPTO_VAULT_CONTRACT_ADDRESS = process.env.REACT_APP_CRYPTO_VAULT_ADDRESS;
const FILE_REGISTRY_CONTRACT_ADDRESS = process.env.REACT_APP_FILE_REGISTRY_ADDRESS;
const MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS = process.env.REACT_APP_MERKLE_BATCH_REGISTRY_ADDRESS;
const SEPOLIA_CHAIN_ID = '0xaa36a7'; // Sepolia Testnet Hex ID

// ─── ABIs — extracted from compiled contracts ─────────────────────────
const FILE_REGISTRY_ABI = [
  "function registerFile(string calldata fileHash, string calldata ipfsCID) external",
  "function registerIssuerCertificate(string calldata fileHash, string calldata ipfsCID, address _issuer) external",
  "function verifyFile(string calldata fileHash) external view returns (bool valid, address owner, string memory ipfsCID, address signer, uint256 timestamp, bool isIssuerCert, address issuerAddress)",
  "function fileExists(string calldata fileHash) external view returns (bool)",
  "function getOwnerFiles(address user) external view returns (string[] memory)",
  "function revokeFile(string calldata fileHash) external",
  "function addIssuer(address _issuer) external",
  "function removeIssuer(address _issuer) external",
  "function getOwner() external view returns (address)",
  "function isAuthorizedIssuer(address _addr) external view returns (bool)",
  "event FileRegistered(string fileHash, address owner, string ipfsCID, address signer, uint256 timestamp, bool isIssuerCert, address issuer)",
  "event FileRevoked(string indexed fileHash, address revokedBy, uint256 timestamp)",
  "event IssuerAuthorized(address indexed issuer, address indexed authorizedBy)",
  "event IssuerRevoked(address indexed issuer, address indexed authorizedBy)",
];

// CryptoVault.sol ABI (updated with issuer support)
const CRYPTO_VAULT_ABI = [
  "function sealFile(string calldata _fileId, string calldata _filename, string calldata _fileHash, string calldata _ipfsCID, string calldata _encryptedHash, string calldata _mongoDbRef, string calldata _cloudinaryUrl, uint256 _fileSize) external",
  "function sealIssuerCertificate(string calldata _fileId, string calldata _filename, string calldata _fileHash, string calldata _ipfsCID, string calldata _encryptedHash, string calldata _mongoDbRef, string calldata _cloudinaryUrl, uint256 _fileSize, address _issuer) external",
  "function verifyFile(string memory _fileId, string memory _currentHash) public returns (bool isMatch)",
  "function quickVerify(string memory _fileId, string memory _currentHash) public view returns (bool)",
  "function revokeFile(string memory _fileId) public",
  "function getFile(string memory _fileId) public view returns (string, string, string, string, uint256, uint256, address, bool, bool, address)",
  "function getOwnerFiles(address _owner) public view returns (string[] memory)",
  "function getStats() public view returns (uint256, uint256, uint256, uint256, uint256)",
  "function getOwner() public view returns (address)",
  "function addIssuer(address _issuer) public",
  "function removeIssuer(address _issuer) public",
  "function addUploader(address _uploader) public",
  "function removeUploader(address _uploader) public",
  "function isAuthorizedIssuer(address _addr) public view returns (bool)",
  "function isAuthorizedUploader(address _addr) public view returns (bool)",
  "event FileSealed(string indexed fileId, string filename, string fileHash, address owner, uint256 timestamp, bool isIssuerCert, address issuer)",
  "event FileVerified(string indexed fileId, bool isMatch, address verifiedBy, uint256 timestamp)",
  "event TamperDetected(string indexed fileId, string expectedHash, string receivedHash, uint256 timestamp)",
  "event FileRevoked(string indexed fileId, address revokedBy, uint256 timestamp)",
];

// MerkleBatchRegistry.sol ABI (batch registration & Merkle membership)
const MERKLE_BATCH_REGISTRY_ABI = [
  "function registerBatch(bytes32 batchId, bytes32 merkleRoot, bytes32[] docHashes, string[] certIds, address[] issuers) external",
  "function verifyCertificate(bytes32 batchId, bytes32 docHash, string certId, address issuer, bytes32[] proof) external view returns (bool valid, bool member, bool revoked)",
  "function batchExists(bytes32 batchId) external view returns (bool registered, bool active)",
  "function getBatch(bytes32 batchId) external view returns (bytes32, bytes32, address, uint256, uint256, bool, bool)",
  "function getCertificate(bytes32 batchId, bytes32 docHash) external view returns (bytes32, bytes32, string, address, bool)",
  "function revokeBatch(bytes32 batchId) external",
  "function revokeCertificate(bytes32 batchId, bytes32 docHash) external",
  "function addIssuer(address _issuer) external",
  "function removeIssuer(address _issuer) external",
  "function getOwner() external view returns (address)",
  "function isAuthorizedIssuer(address _addr) external view returns (bool)",
  "event BatchRegistered(bytes32 indexed batchId, bytes32 indexed merkleRoot, address indexed issuer, uint256 timestamp, uint256 docCount)",
  "event BatchRevoked(bytes32 indexed batchId, address indexed revokedBy, uint256 timestamp)",
  "event CertificateRevoked(bytes32 indexed batchId, bytes32 indexed docHash, address indexed revokedBy, uint256 timestamp)",
  "event IssuerAuthorized(address indexed issuer, address indexed authorizedBy)",
  "event IssuerRevoked(address indexed issuer, address indexed authorizedBy)",
];

export const getTxUrl      = (h) => `https://sepolia.etherscan.io/tx/${h}`;
export const getAddressUrl = (a) => `https://sepolia.etherscan.io/address/${a}`;

// ─── Verification States ────────────────────────────────────
export const VERIFICATION_STATE = {
  VERIFIED:          'VERIFIED',
  HASH_MISMATCH:     'HASH_MISMATCH',
  REVOKED:           'REVOKED',
  NOT_REGISTERED:    'NOT_REGISTERED',
  PENDING:           'PENDING',
  UNVERIFIED:        'UNVERIFIED',
  NETWORK_UNAVAILABLE: 'NETWORK_UNAVAILABLE',
};

// ─── Helper: Ensure Sepolia Network ────────────────────────
const ensureSepoliaNetwork = async () => {
  if (!window.ethereum) return;
  const currentChainId = await window.ethereum.request({ method: 'eth_chainId' });
  if (currentChainId !== SEPOLIA_CHAIN_ID) {
    try {
      await window.ethereum.request({
        method: 'wallet_switchEthereumChain',
        params: [{ chainId: SEPOLIA_CHAIN_ID }],
      });
    } catch (switchError) {
      if (switchError.code === 4902) {
        await window.ethereum.request({
          method: 'wallet_addEthereumChain',
          params: [{
            chainId: SEPOLIA_CHAIN_ID,
            chainName: 'Sepolia Testnet',
            nativeCurrency: { name: 'ETH', symbol: 'ETH', decimals: 18 },
            rpcUrls: ['https://rpc.sepolia.org'],
            blockExplorerUrls: ['https://sepolia.etherscan.io'],
          }],
        });
      }
    }
  }
};

// ─── Helper: get contract instance ──────────────────────────
const getContract = async (address, abi, needSigner = false) => {
  if (!window.ethereum) throw new Error('MetaMask not found!');
  await ensureSepoliaNetwork();
  const provider = new ethers.BrowserProvider(window.ethereum);
  if (needSigner) {
    const signer = await provider.getSigner();
    return new ethers.Contract(address, abi, signer);
  }
  return new ethers.Contract(address, abi, provider);
};

// --- MAIN SEAL FUNCTION -------------------------------------------------------
const formatEthersError = (err) => {
  const reason = err?.reason || err?.shortMessage || err?.data?.message || err?.info?.error?.message || err?.message || 'Unknown blockchain error';
  // Common CryptoVault revert reasons from contract:
  // "Not authorized to upload", "File already sealed", "Invalid file size", "File too large",
  // "File ID required", "File hash required", "Not an authorized issuer", "Invalid issuer"
  return reason;
};

const assertContractHasSelectors = async (contract, requiredSelectors, label) => {
  // Detect outdated/wrong contract deployments before sending a tx/staticCall.
  // Missing selectors on an old contract fall through to fallback and revert as require(false),
  // which is misleading. This check gives an actionable error.
  try {
    const runner = contract.runner;
    const provider = runner?.provider || runner;
    const address = contract.target;
    if (!provider?.getCode || !address) return;
    const code = (await provider.getCode(address))?.toLowerCase() || '';
    if (!code || code === '0x') {
      throw new Error(`No contract bytecode found at ${address}. Check REACT_APP_CRYPTO_VAULT_ADDRESS / network.`);
    }
    const missing = requiredSelectors.filter((sel) => !code.includes(sel.replace('0x', '').toLowerCase()));
    if (missing.length > 0) {
      throw new Error(
        `Deployed contract at ${address} does not match the expected CryptoVault interface (${label}). ` +
        `Missing selector(s): ${missing.join(', ')}. ` +
        `This usually means the contract address points to an outdated or wrong deployment. ` +
        `Redeploy the current CryptoVault contract and update REACT_APP_CRYPTO_VAULT_ADDRESS.`
      );
    }
  } catch (e) {
    if (String(e?.message || '').includes('Deployed contract at') || String(e?.message || '').includes('No contract bytecode')) {
      throw e;
    }
    // If code inspection is unavailable (e.g. provider limitation), continue to normal preflight.
    console.warn('[blockchain] selector preflight skipped:', e?.message || e);
  }
};

const preflightSealOnChain = async (contract, signerAddress, fileData) => {
  const {
    fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize, isIssuerCert, issuer,
  } = fileData;

  // Fail fast with a clear message when the deployed contract is outdated/wrong.
  const requiredSelectors = isIssuerCert && issuer
    ? ['0xae340152', '0x31ba1966'] // sealIssuerCertificate(...), isAuthorizedIssuer(address)
    : ['0x3f2825c6', '0xebb3faeb']; // sealFile(...), isAuthorizedUploader(address)
  await assertContractHasSelectors(
    contract,
    requiredSelectors,
    isIssuerCert && issuer ? 'issuer seal' : 'file seal'
  );

  // Read-only preflight checks (best-effort, clear errors).
  try {
    let isUploader = false;
    let owner = null;
    try {
      [isUploader, owner] = await Promise.all([
        contract.isAuthorizedUploader(signerAddress),
        contract.getOwner(),
      ]);
    } catch (inner) {
      // Backward-compatible fallback for older deployments that exposed the mapping getter but not the helper.
      const [mappedUploader, mappedOwner] = await Promise.all([
        contract.authorizedUploaders(signerAddress),
        contract.getOwner(),
      ]);
      isUploader = mappedUploader;
      owner = mappedOwner;
      console.warn('[blockchain] isAuthorizedUploader() unavailable; used authorizedUploaders() fallback:', inner?.message || inner);
    }
    const isOwner = String(owner).toLowerCase() === String(signerAddress).toLowerCase();

    if (isIssuerCert) {
      let isIssuer = false;
      try {
        isIssuer = await contract.isAuthorizedIssuer(signerAddress);
      } catch (inner) {
        isIssuer = await contract.authorizedIssuers(signerAddress);
        console.warn('[blockchain] isAuthorizedIssuer() unavailable; used authorizedIssuers() fallback:', inner?.message || inner);
      }
      if (!isIssuer && !isOwner) {
        throw new Error('Blockchain preflight failed: connected wallet is not an authorized issuer for this contract.');
      }
    } else {
      if (!isUploader && !isOwner) {
        throw new Error('Blockchain preflight failed: connected wallet is not authorized to upload/seal on this contract (authorized uploader or owner required).');
      }
    }
  } catch (e) {
    // If the contract doesn't expose these methods (older ABI/deploy), continue to staticCall.
    if (String(e?.message || '').includes('Blockchain preflight failed:')) throw e;
    if (String(e?.message || '').includes('Deployed contract at') || String(e?.message || '').includes('No contract bytecode')) throw e;
    console.warn('[blockchain] preflight auth check skipped:', e?.message || e);
  }

  // Check for existing seal to produce a meaningful message.
  try {
    await contract.getFile(fileId);
    // If getFile succeeds, the file already exists on-chain.
    throw new Error('Blockchain preflight failed: file is already sealed on-chain for this fileId.');
  } catch (e) {
    if (String(e?.message || '').includes('already sealed')) throw e;
    // Expected when not found (contract reverts "File not found"). Continue.
  }

  // Static call to surface exact revert reason without spending gas.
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
    const reason = formatEthersError(e);
    throw new Error(`Blockchain preflight (static call) reverted: ${reason}`);
  }
};

export const sealFileOnBlockchain = async (fileData) => {
  if (!window.ethereum) throw new Error('MetaMask not installed!');
  if (!CRYPTO_VAULT_CONTRACT_ADDRESS) {
    throw new Error('CryptoVault smart contract address missing in .env');
  }

  const fileId        = fileData.fileId || '';
  const filename      = fileData.filename || fileData.fileName || 'unnamed';
  const fileHash      = fileData.fileHash || fileData.hash || '';
  const ipfsCID       = fileData.ipfsCID || '';
  const encryptedHash = fileData.encryptedHash || '';
  const mongoDbRef    = fileData.mongoDbRef || fileId || '';
  const cloudinaryUrl = fileData.cloudinaryUrl || '';
  const fileSize      = Math.floor(Number(fileData.fileSize || 0));
  const isIssuerCert  = fileData.isIssuerCert || false;
  const issuer        = fileData.issuer || '';

  if (!fileHash || fileHash.length < 16) throw new Error('Invalid file hash');
  if (fileSize <= 0) throw new Error('File size must be greater than 0');
  if (!fileId) throw new Error('File ID is required for blockchain sealing');

  const contract = await getContract(CRYPTO_VAULT_CONTRACT_ADDRESS, CRYPTO_VAULT_ABI, true);
  const signerAddress = await (await contract.runner.getAddress());

  const normalized = {
    fileId, filename, fileHash, ipfsCID, encryptedHash, mongoDbRef, cloudinaryUrl, fileSize, isIssuerCert, issuer,
  };

  try {
    // Preflight: catches authorization/already-sealed/argument issues with a clear message.
    await preflightSealOnChain(contract, signerAddress, normalized);

    let tx;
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

    const receipt = await tx.wait();

    return {
      success:     true,
      txHash:      receipt.hash,
      blockNumber: receipt.blockNumber,
      gasUsed:     receipt.gasUsed?.toString() || '0',
      isIssuerCert,
    };
  } catch (err) {
    console.error('[blockchain] Smart contract error:', err);
    const reason = formatEthersError(err);
    // Preserve original error for debugging but surface meaningful message.
    const wrapped = new Error(reason);
    wrapped.cause = err;
    throw wrapped;
  }
};

export const verifyFileOnChain = async (fileHash) => {
  if (!window.ethereum) {
    return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: 'MetaMask not found' };
  }

  if (!fileHash || typeof fileHash !== 'string' || fileHash.trim() === '') {
    return { success: false, valid: false, state: 'NOT_REGISTERED', error: 'Invalid file hash' };
  }

  try {
    const ADDRESS = FILE_REGISTRY_CONTRACT_ADDRESS || process.env.REACT_APP_CONTRACT_ADDRESS;
    if (!ADDRESS || ADDRESS === "0xNEW_ADDRESS_HERE") {
      return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: 'FileRegistry contract address missing' };
    }

    const contract = await getContract(ADDRESS, FILE_REGISTRY_ABI, false);
    const hash = fileHash.replace(/^0x/, '').toLowerCase();

    let exists = false;
    try {
      exists = await contract.fileExists(hash);
    } catch (e) {
      return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: `Blockchain call failed: ${e.message}` };
    }

    if (!exists) {
      return { success: true, valid: false, state: 'NOT_REGISTERED' };
    }

    const [valid, owner, ipfsCID, signer, timestamp, isIssuerCert, issuerAddress] = await contract.verifyFile(hash);

    let state = valid ? 'VERIFIED' : 'HASH_MISMATCH';
    if (!exists) state = 'NOT_REGISTERED';

    return {
      success:        true,
      valid,
      state,
      owner,
      ipfsCID,
      signer,
      timestamp: Number(timestamp) > 0 ? new Date(Number(timestamp) * 1000).toISOString() : null,
      isIssuerCert,
      issuerAddress,
    };
  } catch (err) {
    console.error('[blockchain] verifyFileOnChain fatal error:', err.message);
    return {
      success: false,
      valid:   false,
      state:   'NETWORK_UNAVAILABLE',
      error:   err.message,
    };
  }
};

// ─── GET FILE DETAILS ON CHAIN ────────────────────────────────────
export const getFileOnChain = async (fileId) => {
  if (!window.ethereum) {
    return { success: false, error: 'MetaMask not found' };
  }
  if (!fileId || typeof fileId !== 'string') {
    return { success: false, error: 'Invalid file ID' };
  }
  try {
    if (!CRYPTO_VAULT_CONTRACT_ADDRESS) {
      return { success: false, error: 'CryptoVault contract address missing' };
    }
    const contract = await getContract(CRYPTO_VAULT_CONTRACT_ADDRESS, CRYPTO_VAULT_ABI, false);
    const [fid, filename, fileHash, ipfsCID, fileSize, uploadedAt, owner, isRevoked, isIssuerCert, issuerAddress] =
      await contract.getFile(fileId);
    return {
      success:        true,
      fileId:         fid,
      filename,
      fileHash,
      ipfsCID,
      fileSize:       Number(fileSize),
      uploadedAt:     Number(uploadedAt) > 0 ? new Date(Number(uploadedAt) * 1000).toISOString() : null,
      owner,
      isRevoked,
      isIssuerCert,
      issuerAddress,
    };
  } catch (err) {
    return { success: false, error: err.message };
  }
};

// ─── MERKLE BATCH REGISTRY (client-side signing) ──────────────────────

const getMerkleContract = async (needSigner = false) => {
  if (!window.ethereum) throw new Error('MetaMask not found!');
  await ensureSepoliaNetwork();
  const provider = new ethers.BrowserProvider(window.ethereum);
  if (needSigner) {
    const signer = await provider.getSigner();
    return new ethers.Contract(MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS, MERKLE_BATCH_REGISTRY_ABI, signer);
  }
  return new ethers.Contract(MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS, MERKLE_BATCH_REGISTRY_ABI, provider);
};

export const registerBatchOnChain = async (batchId, rootHash, docHashes, certIds, issuers) => {
  if (!window.ethereum) throw new Error('MetaMask not installed!');
  if (!MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS) {
    throw new Error('MerkleBatchRegistry contract address missing in .env');
  }
  if (!batchId || !batchId.startsWith('0x') || batchId.length !== 66) {
    throw new Error('Invalid batchId (expect 0x + 64 hex)');
  }
  if (!rootHash || !rootHash.startsWith('0x') || rootHash.length !== 66) {
    throw new Error('Invalid rootHash (expect 0x + 64 hex)');
  }
  if (!docHashes || docHashes.length === 0) throw new Error('Batch must contain at least one document');
  for (const h of docHashes) {
    if (!h || !h.startsWith('0x') || h.length !== 66) throw new Error('Invalid docHash in batch');
  }

  const contract = await getMerkleContract(true);

  const tx = await contract.registerBatch(
    batchId, rootHash, docHashes, certIds, issuers,
    { gasLimit: 1200000 }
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
  if (!window.ethereum) {
    return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: 'MetaMask not found' };
  }
  if (!MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS) {
    return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: 'MerkleBatchRegistry contract address missing' };
  }
  try {
    const contract = await getMerkleContract(false);
    const [valid, member, revoked] = await contract.verifyCertificate(
      batchId, docHash, certId, issuer, proof
    );
    return { success: true, valid, member, revoked };
  } catch (err) {
    return { success: false, valid: false, state: 'NETWORK_UNAVAILABLE', error: err.message };
  }
};

export const batchExistsOnChain = async (batchId) => {
  if (!window.ethereum) return { success: false, registered: false, active: false, error: 'MetaMask not found' };
  if (!MERKLE_BATCH_REGISTRY_CONTRACT_ADDRESS) {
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