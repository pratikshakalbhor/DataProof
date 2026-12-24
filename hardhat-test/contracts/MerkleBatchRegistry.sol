// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

/**
 * @title MerkleBatchRegistry
 * @notice Batch registration and verification of document certificates using a Merkle tree.
 *
 * Design notes (hashing distinction):
 *  - Document fingerprint = SHA-256(raw file bytes), computed OFF-chain (browser window.crypto.subtle
 *    or Go crypto/sha256). SHA-256 is NOT natively available in Solidity, so it is never computed on-chain.
 *  - Merkle tree leaf / root hashing = keccak256, Solidity's native hash. Each leaf is
 *    keccak256(abi.encode(docHash, certId, issuer, batchId, chainId, this)).
 *  - Frontend (ethers keccak256 + ABI encoding) and Solidity must produce identical leaves/roots for
 *    identical inputs; this is enforced by shared test vectors.
 *
 * No raw certificate contents or personally identifying information is stored on-chain: only
 * fixed-size hashes (bytes32), addresses, and batch identifiers.
 */

contract MerkleBatchRegistry {

    address public immutable owner;

    // Authorized issuers (owner is always authorized).
    mapping(address => bool) public authorizedIssuers;

    // ─────────────────────────────────────────────────────────
    // Batch state
    // ─────────────────────────────────────────────────────────
    struct Batch {
        bytes32 batchId;       // unique batch identifier
        bytes32 merkleRoot;    // registered Merkle root
        address issuer;        // registering issuer
        uint256 timestamp;     // registration timestamp
        uint256 docCount;      // number of documents in batch
        bool registered;       // root has been registered on-chain
        bool active;           // false if the whole batch is revoked
    }

    mapping(bytes32 => Batch) public batches;        // batchId -> Batch
    mapping(bytes32 => bool) public batchIdExists;   // uniqueness guard

    // ─────────────────────────────────────────────────────────
    // Certificate state (individual membership + revocation)
    // ─────────────────────────────────────────────────────────
    struct Certificate {
        bytes32 batchId;
        bytes32 docHash;
        string certId;
        address issuer;
        bool revoked;
    }

    // certificate lookup: keccak256(batchId || docHash) -> Certificate
    mapping(bytes32 => Certificate) public certificates;

    // ─────────────────────────────────────────────────────────
    // Events
    // ─────────────────────────────────────────────────────────
    event BatchRegistered(
        bytes32 indexed batchId,
        bytes32 indexed merkleRoot,
        address indexed issuer,
        uint256 timestamp,
        uint256 docCount
    );
    event BatchRevoked(
        bytes32 indexed batchId,
        address indexed revokedBy,
        uint256 timestamp
    );
    event CertificateRevoked(
        bytes32 indexed batchId,
        bytes32 indexed docHash,
        address indexed revokedBy,
        uint256 timestamp
    );
    event IssuerAuthorized(address indexed issuer, address indexed authorizedBy);
    event IssuerRevoked(address indexed issuer, address indexed authorizedBy);

    // ─────────────────────────────────────────────────────────
    // Modifiers
    // ─────────────────────────────────────────────────────────
    modifier onlyOwner() {
        require(msg.sender == owner, "Only owner allowed");
        _;
    }

    modifier onlyAuthorizedIssuer() {
        require(
            authorizedIssuers[msg.sender] || msg.sender == owner,
            "Not an authorized issuer"
        );
        _;
    }

    constructor() {
        owner = msg.sender;
        authorizedIssuers[msg.sender] = true; // Deployer is first authorized issuer
    }

    // ─────────────────────────────────────────────────────────
    // Issuer management (owner only)
    // ─────────────────────────────────────────────────────────
    function addIssuer(address _issuer) external onlyOwner {
        require(_issuer != address(0), "Invalid issuer");
        authorizedIssuers[_issuer] = true;
        emit IssuerAuthorized(_issuer, msg.sender);
    }

    function removeIssuer(address _issuer) external onlyOwner {
        require(_issuer != owner, "Cannot remove owner");
        require(authorizedIssuers[_issuer], "Not an authorized issuer");
        authorizedIssuers[_issuer] = false;
        emit IssuerRevoked(_issuer, msg.sender);
    }

    function isAuthorizedIssuer(address _addr) external view returns (bool) {
        return authorizedIssuers[_addr];
    }

    function getOwner() external view returns (address) {
        return owner;
    }

    // ─────────────────────────────────────────────────────────
    // Helpers
    // ─────────────────────────────────────────────────────────
    function _certKey(bytes32 batchId, bytes32 docHash) internal pure returns (bytes32) {
        return keccak256(abi.encodePacked(batchId, docHash));
    }

    // Leaf hash convention (must match frontend exactly):
    // keccak256(abi.encode(docHash, certId, issuer, batchId, chainId, this))
    function _computeLeaf(
        bytes32 docHash,
        string calldata certId,
        address issuer,
        bytes32 batchId
    ) internal view returns (bytes32) {
        return keccak256(
            abi.encode(docHash, certId, issuer, batchId, block.chainid, address(this))
        );
    }

    // ─────────────────────────────────────────────────────────
    // Batch registration (authorized issuers only)
    // ─────────────────────────────────────────────────────────
    function registerBatch(
        bytes32 batchId,
        bytes32 merkleRoot,
        bytes32[] calldata docHashes,
        string[] calldata certIds,
        address[] calldata issuers
    ) external onlyAuthorizedIssuer {
        require(batchId != bytes32(0), "Batch ID required");
        require(!batchIdExists[batchId], "Duplicate batch registration");
        require(merkleRoot != bytes32(0), "Invalid root registration");
        require(docHashes.length > 0, "Empty batch registration");
        require(docHashes.length == certIds.length, "docHashes/certIds length mismatch");
        require(docHashes.length == issuers.length, "docHashes/issuers length mismatch");

        // Register each certificate and build reverse index
        for (uint256 i = 0; i < docHashes.length; i++) {
            require(docHashes[i] != bytes32(0), "Invalid document hash");
            bytes32 key = _certKey(batchId, docHashes[i]);
            // Prevent duplicate certificate within any batch (batchId+docHash is unique).
            if (certificates[key].docHash != bytes32(0)) {
                revert("Certificate already registered");
            }
            certificates[key] = Certificate({
                batchId: batchId,
                docHash: docHashes[i],
                certId: certIds[i],
                issuer: issuers[i],
                revoked: false
            });
        }

        batches[batchId] = Batch({
            batchId: batchId,
            merkleRoot: merkleRoot,
            issuer: msg.sender,
            timestamp: block.timestamp,
            docCount: uint256(docHashes.length),
            registered: true,
            active: true
        });
        batchIdExists[batchId] = true;

        emit BatchRegistered(batchId, merkleRoot, msg.sender, block.timestamp, uint256(docHashes.length));
    }

    // ─────────────────────────────────────────────────────────
    // Individual membership verification
    // ─────────────────────────────────────────────────────────
    /**
     * @notice Verify that a document is a member of a batch and not revoked.
     * @return valid   true if batch exists, active, root matches, and proof verifies
     * @return member  true if the leaf is a proven member of the registered root
     * @return revoked true if this individual certificate is revoked
     */
    function verifyCertificate(
        bytes32 batchId,
        bytes32 docHash,
        string calldata certId,
        address issuer,
        bytes32[] calldata proof
    )
        external
        view
        returns (bool valid, bool member, bool revoked)
    {
        Batch storage b = batches[batchId];
        if (!b.registered || !b.active) {
            return (false, false, false);
        }
        if (b.merkleRoot == bytes32(0)) {
            return (false, false, false);
        }
        if (b.issuer != issuer) {
            return (false, false, false);
        }

        bytes32 leaf = _computeLeaf(docHash, certId, issuer, batchId);
        member = MerkleProof.verify(proof, b.merkleRoot, leaf);

        bytes32 key = _certKey(batchId, docHash);
        Certificate storage cert = certificates[key];
        revoked = cert.revoked;

        valid = member && !revoked;
        return (valid, member, revoked);
    }

    // Quick check: is a batch registered & active?
    function batchExists(bytes32 batchId) external view returns (bool registered, bool active) {
        Batch storage b = batches[batchId];
        return (b.registered, b.active);
    }

    // Get batch info
    function getBatch(bytes32 batchId)
        external
        view
        returns (
            bytes32,
            bytes32,
            address,
            uint256,
            uint256,
            bool,
            bool
        )
    {
        Batch storage b = batches[batchId];
        return (
            b.batchId,
            b.merkleRoot,
            b.issuer,
            b.timestamp,
            b.docCount,
            b.registered,
            b.active
        );
    }

    // Get certificate info
    function getCertificate(bytes32 batchId, bytes32 docHash)
        external
        view
        returns (
            bytes32,
            bytes32,
            string memory,
            address,
            bool
        )
    {
        bytes32 key = _certKey(batchId, docHash);
        Certificate storage c = certificates[key];
        return (c.batchId, c.docHash, c.certId, c.issuer, c.revoked);
    }

    // ─────────────────────────────────────────────────────────
    // Revocation
    // ─────────────────────────────────────────────────────────
    /**
     * @notice Revoke an entire batch (issuer or owner only).
     */
    function revokeBatch(bytes32 batchId) external {
        Batch storage b = batches[batchId];
        require(b.registered, "Batch not registered");
        require(b.active, "Batch already revoked");
        require(
            msg.sender == b.issuer || msg.sender == owner || authorizedIssuers[msg.sender],
            "Not allowed to revoke batch"
        );
        b.active = false;
        emit BatchRevoked(batchId, msg.sender, block.timestamp);
    }

    /**
     * @notice Revoke an individual certificate within a batch (issuer or owner only).
     */
    function revokeCertificate(bytes32 batchId, bytes32 docHash) external {
        bytes32 key = _certKey(batchId, docHash);
        Certificate storage c = certificates[key];
        require(c.docHash != bytes32(0), "Certificate not found");
        require(!c.revoked, "Certificate already revoked");
        require(
            msg.sender == c.issuer || msg.sender == owner || authorizedIssuers[msg.sender],
            "Not allowed to revoke certificate"
        );
        c.revoked = true;
        emit CertificateRevoked(batchId, docHash, msg.sender, block.timestamp);
    }
}

// ─────────────────────────────────────────────────────────
// MerkleProof library (OpenZeppelin-compatible, top-level)
// Verifies a Merkle proof against a root using keccak256.
// Pair sorting: smaller hash first (by byte comparison), matching OZ MerkleProof.
// ─────────────────────────────────────────────────────────
library MerkleProof {
    function verify(bytes32[] memory proof, bytes32 root, bytes32 leaf) internal pure returns (bool) {
        if (proof.length == 0) {
            return leaf == root;
        }
        bytes32 computedHash = leaf;
        for (uint256 i = 0; i < proof.length; i++) {
            if (computedHash <= proof[i]) {
                computedHash = keccak256(abi.encodePacked(computedHash, proof[i]));
            } else {
                computedHash = keccak256(abi.encodePacked(proof[i], computedHash));
            }
        }
        return computedHash == root;
    }
}
