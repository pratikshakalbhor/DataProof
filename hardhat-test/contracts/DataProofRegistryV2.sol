// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

/**
 * @title DataProofRegistryV2
 * @notice Hybrid document registration supporting permissionless personal self-registration
 *         and explicit approved institutional certificate issuance.
 *         Preserves independent per-wallet/per-mode registrations so public registration
 *         never blocks institutional issuance and identical files can be registered
 *         independently by different wallets.
 */
contract DataProofRegistryV2 {
    enum RegistrationMode {
        PERSONAL,
        INSTITUTIONAL
    }

    struct ProofRecord {
        bytes32 proofId;
        bytes32 docHash;
        string fileId;
        string ipfsCID;
        uint256 fileSize;
        address registrant;
        address issuer;
        address recipient;
        string certificateId;
        RegistrationMode mode;
        uint256 issuerEpoch;
        uint256 timestamp;
        bool exists;
        bool revoked;
        uint256 revokedAt;
        address revokedBy;
    }

    address public owner;
    mapping(address => bool) public approvedIssuers;
    mapping(address => string) public issuerNames;
    mapping(address => uint256) public issuerEpoch;

    mapping(bytes32 => ProofRecord) private proofs;
    mapping(bytes32 => bytes32[]) private hashToProofIds;
    mapping(address => bytes32[]) private registrantProofIds;
    mapping(bytes32 => bytes32) private scopedFileIdToProofId;
    mapping(bytes32 => bytes32) private fileIdToProofId;

    uint256 public totalProofs;
    uint256 public totalPersonalProofs;
    uint256 public totalInstitutionalProofs;
    uint256 public totalRevoked;

    event DocumentRegistered(
        bytes32 indexed proofId,
        bytes32 indexed docHash,
        address indexed registrant,
        address issuer,
        uint8 mode,
        string fileId,
        string ipfsCID,
        uint256 fileSize,
        uint256 timestamp
    );
    event ProofRevoked(bytes32 indexed proofId, address indexed revokedBy, uint256 timestamp);
    event IssuerAuthorized(address indexed issuer, string name, address indexed authorizedBy);
    event IssuerRevoked(address indexed issuer, address indexed revokedBy);

    modifier onlyOwner() {
        require(msg.sender == owner, "Only owner allowed");
        _;
    }

    modifier onlyApprovedIssuer() {
        require(approvedIssuers[msg.sender], "Not an approved issuer");
        _;
    }

    constructor() {
        owner = msg.sender;
        approvedIssuers[msg.sender] = true;
        issuerEpoch[msg.sender] = 1;
        issuerNames[msg.sender] = "Contract Owner";
        emit IssuerAuthorized(msg.sender, "Contract Owner", msg.sender);
    }

    function computeProofId(
        bytes32 docHash,
        address registrant,
        RegistrationMode mode
    ) public pure returns (bytes32) {
        return keccak256(abi.encodePacked(docHash, registrant, uint8(mode)));
    }

    /**
     * @notice Public self-registration for any wallet without admin authorization.
     */
    function registerPersonalDocument(
        bytes32 docHash,
        string calldata fileId,
        string calldata ipfsCID,
        uint256 fileSize
    ) external returns (bytes32 proofId) {
        require(docHash != bytes32(0), "Document hash required");
        require(bytes(fileId).length > 0, "File ID required");
        require(fileSize > 0, "Invalid file size");

        bytes32 scopedKey = keccak256(abi.encodePacked(fileId, msg.sender, uint8(RegistrationMode.PERSONAL)));
        require(scopedFileIdToProofId[scopedKey] == bytes32(0), "File ID already registered for wallet and mode");

        proofId = computeProofId(docHash, msg.sender, RegistrationMode.PERSONAL);
        require(!proofs[proofId].exists, "Duplicate registration for wallet and mode");

        proofs[proofId] = ProofRecord({
            proofId: proofId,
            docHash: docHash,
            fileId: fileId,
            ipfsCID: ipfsCID,
            fileSize: fileSize,
            registrant: msg.sender,
            issuer: address(0),
            recipient: msg.sender,
            certificateId: "",
            mode: RegistrationMode.PERSONAL,
            issuerEpoch: 0,
            timestamp: block.timestamp,
            exists: true,
            revoked: false,
            revokedAt: 0,
            revokedBy: address(0)
        });

        hashToProofIds[docHash].push(proofId);
        registrantProofIds[msg.sender].push(proofId);
        scopedFileIdToProofId[scopedKey] = proofId;
        bytes32 globalFileIdKey = keccak256(bytes(fileId));
        if (fileIdToProofId[globalFileIdKey] == bytes32(0)) {
            fileIdToProofId[globalFileIdKey] = proofId;
        }

        totalProofs++;
        totalPersonalProofs++;

        emit DocumentRegistered(
            proofId,
            docHash,
            msg.sender,
            address(0),
            uint8(RegistrationMode.PERSONAL),
            fileId,
            ipfsCID,
            fileSize,
            block.timestamp
        );
    }

    /**
     * @notice Institutional certificate issuance. Only approved issuers may call;
     *         issuer is always bound to msg.sender to prevent impersonation.
     */
    function issueInstitutionalCertificate(
        bytes32 docHash,
        string calldata fileId,
        string calldata ipfsCID,
        uint256 fileSize,
        address recipient,
        string calldata certificateId
    ) external onlyApprovedIssuer returns (bytes32 proofId) {
        require(docHash != bytes32(0), "Document hash required");
        require(bytes(fileId).length > 0 && bytes(fileId).length <= 64, "Invalid file ID");
        require(fileSize > 0, "Invalid file size");
        require(recipient != address(0), "Invalid recipient");
        require(bytes(certificateId).length > 0, "Certificate ID required");

        bytes32 scopedKey = keccak256(abi.encodePacked(fileId, msg.sender, uint8(RegistrationMode.INSTITUTIONAL)));
        require(scopedFileIdToProofId[scopedKey] == bytes32(0), "File ID already registered for wallet and mode");

        proofId = computeProofId(docHash, msg.sender, RegistrationMode.INSTITUTIONAL);
        require(!proofs[proofId].exists, "Duplicate registration for wallet and mode");

        proofs[proofId] = ProofRecord({
            proofId: proofId,
            docHash: docHash,
            fileId: fileId,
            ipfsCID: ipfsCID,
            fileSize: fileSize,
            registrant: msg.sender,
            issuer: msg.sender,
            recipient: recipient,
            certificateId: certificateId,
            mode: RegistrationMode.INSTITUTIONAL,
            issuerEpoch: issuerEpoch[msg.sender],
            timestamp: block.timestamp,
            exists: true,
            revoked: false,
            revokedAt: 0,
            revokedBy: address(0)
        });

        hashToProofIds[docHash].push(proofId);
        registrantProofIds[msg.sender].push(proofId);
        scopedFileIdToProofId[scopedKey] = proofId;
        bytes32 globalFileIdKey = keccak256(bytes(fileId));
        if (fileIdToProofId[globalFileIdKey] == bytes32(0)) {
            fileIdToProofId[globalFileIdKey] = proofId;
        }

        totalProofs++;
        totalInstitutionalProofs++;

        emit DocumentRegistered(
            proofId,
            docHash,
            msg.sender,
            msg.sender,
            uint8(RegistrationMode.INSTITUTIONAL),
            fileId,
            ipfsCID,
            fileSize,
            block.timestamp
        );
    }

    function revokeProof(bytes32 proofId) external {
        ProofRecord storage p = proofs[proofId];
        require(p.exists, "Proof not found");
        require(!p.revoked, "Proof already revoked");
        require(
            msg.sender == p.registrant ||
                msg.sender == owner ||
                (p.mode == RegistrationMode.INSTITUTIONAL && msg.sender == p.issuer),
            "Not authorized to revoke"
        );

        p.revoked = true;
        p.revokedAt = block.timestamp;
        p.revokedBy = msg.sender;
        totalRevoked++;

        emit ProofRevoked(proofId, msg.sender, block.timestamp);
    }

    function verifyProof(bytes32 proofId)
        external
        view
        returns (
            bool exists,
            bytes32 docHash,
            address registrant,
            address issuer,
            uint8 mode,
            bool revoked,
            bool issuerActive,
            uint256 timestamp,
            string memory fileId,
            string memory ipfsCID
        )
    {
        ProofRecord memory p = proofs[proofId];
        if (!p.exists) {
            return (false, bytes32(0), address(0), address(0), 0, false, false, 0, "", "");
        }
        bool active = p.mode == RegistrationMode.INSTITUTIONAL
            ? (approvedIssuers[p.issuer] && p.issuerEpoch == issuerEpoch[p.issuer])
            : true;
        return (
            true,
            p.docHash,
            p.registrant,
            p.issuer,
            uint8(p.mode),
            p.revoked,
            active,
            p.timestamp,
            p.fileId,
            p.ipfsCID
        );
    }

    function getProofByFileId(string calldata fileId)
        external
        view
        returns (
            bytes32 proofId,
            bytes32 docHash,
            address registrant,
            address issuer,
            uint8 mode,
            bool revoked,
            bool issuerActive,
            uint256 timestamp,
            string memory ipfsCID
        )
    {
        bytes32 pid = fileIdToProofId[keccak256(bytes(fileId))];
        ProofRecord memory p = proofs[pid];
        if (!p.exists) {
            return (bytes32(0), bytes32(0), address(0), address(0), 0, false, false, 0, "");
        }
        bool active = p.mode == RegistrationMode.INSTITUTIONAL
            ? (approvedIssuers[p.issuer] && p.issuerEpoch == issuerEpoch[p.issuer])
            : true;
        return (
            p.proofId,
            p.docHash,
            p.registrant,
            p.issuer,
            uint8(p.mode),
            p.revoked,
            active,
            p.timestamp,
            p.ipfsCID
        );
    }

    function getProofByFileIdAndRegistrant(
        string calldata fileId,
        address registrant,
        uint8 mode
    )
        external
        view
        returns (
            bytes32 proofId,
            bytes32 docHash,
            address recRegistrant,
            address issuer,
            uint8 recMode,
            bool revoked,
            bool issuerActive,
            uint256 timestamp,
            string memory ipfsCID
        )
    {
        bytes32 pid = scopedFileIdToProofId[keccak256(abi.encodePacked(fileId, registrant, mode))];
        ProofRecord memory p = proofs[pid];
        if (!p.exists) {
            return (bytes32(0), bytes32(0), address(0), address(0), 0, false, false, 0, "");
        }
        bool active = p.mode == RegistrationMode.INSTITUTIONAL
            ? (approvedIssuers[p.issuer] && p.issuerEpoch == issuerEpoch[p.issuer])
            : true;
        return (
            p.proofId,
            p.docHash,
            p.registrant,
            p.issuer,
            uint8(p.mode),
            p.revoked,
            active,
            p.timestamp,
            p.ipfsCID
        );
    }

    function getProofIdsByHash(bytes32 docHash) external view returns (bytes32[] memory) {
        return hashToProofIds[docHash];
    }

    function getRegistrantProofIds(address registrant) external view returns (bytes32[] memory) {
        return registrantProofIds[registrant];
    }

    function authorizeIssuer(address issuer, string calldata name) external onlyOwner {
        require(issuer != address(0), "Invalid issuer");
        if (!approvedIssuers[issuer]) {
            issuerEpoch[issuer] += 1;
        }
        approvedIssuers[issuer] = true;
        issuerNames[issuer] = name;
        emit IssuerAuthorized(issuer, name, msg.sender);
    }

    function revokeIssuer(address issuer) external onlyOwner {
        require(issuer != owner, "Cannot remove owner");
        approvedIssuers[issuer] = false;
        emit IssuerRevoked(issuer, msg.sender);
    }

    function isApprovedIssuer(address account) external view returns (bool) {
        return approvedIssuers[account];
    }

    function getOwner() external view returns (address) {
        return owner;
    }
}
