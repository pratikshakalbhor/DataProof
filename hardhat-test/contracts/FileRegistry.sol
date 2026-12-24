// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

contract FileRegistry {

    // Role-based access control
    address public owner;
    mapping(address => bool) public authorizedIssuers;

    // Self-registration: anyone can register their own document hash
    // Trusted issuer certificates: only authorized issuers can register
    struct File {
        address owner;
        string  ipfsCID;
        address signerAddress;
        uint256 timestamp;
        bool    exists;
        bool    isIssuerCert;     // true if registered by trusted issuer
        address issuerAddress;    // issuer wallet (if isIssuerCert)
    }

    mapping(string  => File)     private files;
    mapping(address => string[]) private userFiles;
    mapping(string => bool)      public issuerCertificates; // hash => is issuer cert

    event FileRegistered(
        string  fileHash,
        string  ipfsCID,
        address owner,
        address signer,
        uint256 timestamp,
        bool    isIssuerCert,
        address issuer
    );
    event FileRevoked(string indexed fileHash, address revokedBy, uint256 timestamp);
    event IssuerAuthorized(address indexed issuer, address indexed authorizedBy);
    event IssuerRevoked(address indexed issuer, address indexed authorizedBy);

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

    // ── Self-registration: any connected wallet can register their own hash ──
    function registerFile(string calldata fileHash, string calldata ipfsCID) external {
        require(bytes(fileHash).length > 0, "File hash required");
        require(!files[fileHash].exists, "File already registered");
        files[fileHash] = File({
            owner:         msg.sender,
            ipfsCID:       ipfsCID,
            signerAddress: msg.sender,
            timestamp:     block.timestamp,
            exists:        true,
            isIssuerCert:  false,
            issuerAddress: address(0)
        });
        userFiles[msg.sender].push(fileHash);
        emit FileRegistered(fileHash, ipfsCID, msg.sender, msg.sender, block.timestamp, false, address(0));
    }

    // ── Trusted issuer registration: only authorized issuers ──
    function registerIssuerCertificate(
        string calldata fileHash,
        string calldata ipfsCID,
        address _issuer
    ) external onlyAuthorizedIssuer {
        require(!files[fileHash].exists, "File already registered");
        require(_issuer != address(0), "Invalid issuer address");
        files[fileHash] = File({
            owner:         _issuer,
            ipfsCID:       ipfsCID,
            signerAddress: msg.sender,
            timestamp:     block.timestamp,
            exists:        true,
            isIssuerCert:  true,
            issuerAddress: _issuer
        });
        userFiles[_issuer].push(fileHash);
        issuerCertificates[fileHash] = true;
        emit FileRegistered(fileHash, ipfsCID, _issuer, msg.sender, block.timestamp, true, _issuer);
    }

    // ── Verify: returns detailed info ──
    function verifyFile(string calldata fileHash)
        external view
        returns (bool valid, address owner, string memory ipfsCID, address signer, uint256 timestamp, bool isIssuerCert, address issuerAddress)
    {
        if (!files[fileHash].exists) {
            return (false, address(0), "", address(0), 0, false, address(0));
        }
        File memory f = files[fileHash];
        return (true, f.owner, f.ipfsCID, f.signerAddress, f.timestamp, f.isIssuerCert, f.issuerAddress);
    }

    // ── Revocation: owner or authorized issuer can revoke ──
    function revokeFile(string calldata fileHash) external {
        require(files[fileHash].exists, "File not found");
        require(
            msg.sender == files[fileHash].owner ||
            msg.sender == files[fileHash].issuerAddress ||
            msg.sender == owner ||
            authorizedIssuers[msg.sender],
            "Not allowed to revoke"
        );
        require(!files[fileHash].exists || files[fileHash].exists, "Already processed");
        files[fileHash].exists = false;
        emit FileRevoked(fileHash, msg.sender, block.timestamp);
    }

    function fileExists(string calldata fileHash) external view returns (bool) {
        return files[fileHash].exists;
    }

    function getOwnerFiles(address user) external view returns (string[] memory) {
        return userFiles[user];
    }

    function addIssuer(address _issuer) external onlyOwner {
        require(_issuer != address(0), "Invalid issuer");
        authorizedIssuers[_issuer] = true;
        emit IssuerAuthorized(_issuer, msg.sender);
    }

    function removeIssuer(address _issuer) external onlyOwner {
        require(_issuer != owner, "Cannot remove owner");
        authorizedIssuers[_issuer] = false;
        emit IssuerRevoked(_issuer, msg.sender);
    }

    function getOwner() external view returns (address) {
        return owner;
    }

    function isAuthorizedIssuer(address _addr) external view returns (bool) {
        return authorizedIssuers[_addr];
    }
}