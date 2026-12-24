// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

contract CryptoVault {

    address public owner;
    mapping(address => bool) public authorizedUploaders;
    mapping(address => bool) public authorizedIssuers;

    struct FileRecord {
        string  fileId;
        string  filename;
        string  fileHash;
        string  ipfsCID;
        string  encryptedHash;
        string  mongoDbRef;
        string  cloudinaryUrl;
        uint256 fileSize;
        uint256 timestamp;
        address owner;
        bool    exists;
        bool    isRevoked;
        bool    isIssuerCert;
        address issuerAddress;
    }

    struct VerificationLog {
        string  fileId;
        string  verifiedHash;
        bool    isMatch;
        uint256 timestamp;
        address verifiedBy;
    }

    struct AccessLog {
        string  fileId;
        address accessor;
        string  action;
        uint256 timestamp;
    }

    mapping(string => FileRecord)    private files;
    mapping(address => string[])     private ownerFiles;
    mapping(string => address[])     public  sharedAccess;
    string[]                         private allFileIds;
    VerificationLog[]                private verificationLogs;
    AccessLog[]                      private accessLogs;

    uint256 public totalFiles;
    uint256 public totalVerifications;
    uint256 public totalTamperDetected;
    uint256 public totalRevoked;
    uint256 public totalIssuerCerts;

    event FileSealed(string indexed fileId, string filename, string fileHash, address owner, uint256 timestamp, bool isIssuerCert, address issuer);
    event FileVerified(string indexed fileId, bool isMatch, address verifiedBy, uint256 timestamp);
    event TamperDetected(string indexed fileId, string expectedHash, string receivedHash, uint256 timestamp);
    event FileRevoked(string indexed fileId, address revokedBy, uint256 timestamp);
    event IssuerAuthorized(address indexed issuer, address indexed authorizedBy);
    event IssuerRevoked(address indexed issuer, address indexed authorizedBy);

    modifier onlyOwner() {
        require(msg.sender == owner, "Only owner allowed");
        _;
    }

    modifier onlyAuthorized() {
        require(
            authorizedUploaders[msg.sender] || msg.sender == owner,
            "Not authorized to upload"
        );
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
        authorizedUploaders[msg.sender] = true;
        authorizedIssuers[msg.sender] = true;
    }

    function sealFile(
        string memory _fileId,
        string memory _filename,
        string memory _fileHash,
        string memory _ipfsCID,
        string memory _encryptedHash,
        string memory _mongoDbRef,
        string memory _cloudinaryUrl,
        uint256 _fileSize
    ) public onlyAuthorized {
        require(_fileSize > 0, "Invalid file size");
        require(_fileSize <= 100 * 1024 * 1024, "File too large");
        require(!files[_fileId].exists, "File already sealed");
        require(bytes(_fileId).length > 0, "File ID required");
        require(bytes(_fileHash).length > 0, "File hash required");

        files[_fileId] = FileRecord({
            fileId: _fileId,
            filename: _filename,
            fileHash: _fileHash,
            ipfsCID: _ipfsCID,
            encryptedHash: _encryptedHash,
            mongoDbRef: _mongoDbRef,
            cloudinaryUrl: _cloudinaryUrl,
            fileSize: _fileSize,
            timestamp: block.timestamp,
            owner: msg.sender,
            exists: true,
            isRevoked: false,
            isIssuerCert: false,
            issuerAddress: address(0)
        });

        ownerFiles[msg.sender].push(_fileId);
        allFileIds.push(_fileId);
        totalFiles++;
        accessLogs.push(AccessLog(_fileId, msg.sender, "upload", block.timestamp));
        emit FileSealed(_fileId, _filename, _fileHash, msg.sender, block.timestamp, false, address(0));
    }

    function sealIssuerCertificate(
        string memory _fileId,
        string memory _filename,
        string memory _fileHash,
        string memory _ipfsCID,
        string memory _encryptedHash,
        string memory _mongoDbRef,
        string memory _cloudinaryUrl,
        uint256 _fileSize,
        address _issuer
    ) public onlyAuthorizedIssuer {
        require(_fileSize > 0, "Invalid file size");
        require(_fileSize <= 100 * 1024 * 1024, "File too large");
        require(!files[_fileId].exists, "File already sealed");
        require(bytes(_fileId).length > 0, "File ID required");
        require(bytes(_fileHash).length > 0, "File hash required");
        require(_issuer != address(0), "Invalid issuer");

        files[_fileId] = FileRecord({
            fileId: _fileId,
            filename: _filename,
            fileHash: _fileHash,
            ipfsCID: _ipfsCID,
            encryptedHash: _encryptedHash,
            mongoDbRef: _mongoDbRef,
            cloudinaryUrl: _cloudinaryUrl,
            fileSize: _fileSize,
            timestamp: block.timestamp,
            owner: _issuer,
            exists: true,
            isRevoked: false,
            isIssuerCert: true,
            issuerAddress: _issuer
        });

        ownerFiles[_issuer].push(_fileId);
        allFileIds.push(_fileId);
        totalFiles++;
        totalIssuerCerts++;
        accessLogs.push(AccessLog(_fileId, msg.sender, "issuer_upload", block.timestamp));
        emit FileSealed(_fileId, _filename, _fileHash, _issuer, block.timestamp, true, _issuer);
    }

    function verifyFile(string memory _fileId, string memory _currentHash)
        public returns (bool isMatch)
    {
        require(files[_fileId].exists, "File not found");
        require(!files[_fileId].isRevoked, "File revoked");

        isMatch = keccak256(abi.encodePacked(files[_fileId].fileHash)) ==
                  keccak256(abi.encodePacked(_currentHash));

        verificationLogs.push(VerificationLog(_fileId, _currentHash, isMatch, block.timestamp, msg.sender));
        accessLogs.push(AccessLog(_fileId, msg.sender, "verify", block.timestamp));
        totalVerifications++;
        emit FileVerified(_fileId, isMatch, msg.sender, block.timestamp);

        if (!isMatch) {
            totalTamperDetected++;
            emit TamperDetected(_fileId, files[_fileId].fileHash, _currentHash, block.timestamp);
        }
        return isMatch;
    }

    function quickVerify(string memory _fileId, string memory _currentHash)
        public view returns (bool)
    {
        require(files[_fileId].exists, "File not found");
        return keccak256(abi.encodePacked(files[_fileId].fileHash)) ==
               keccak256(abi.encodePacked(_currentHash));
    }

    function revokeFile(string memory _fileId) public {
        require(files[_fileId].exists, "File not found");
        require(
            msg.sender == files[_fileId].owner ||
            msg.sender == files[_fileId].issuerAddress ||
            msg.sender == owner ||
            authorizedIssuers[msg.sender],
            "Not allowed to revoke"
        );
        require(!files[_fileId].isRevoked, "Already revoked");
        files[_fileId].isRevoked = true;
        totalRevoked++;
        accessLogs.push(AccessLog(_fileId, msg.sender, "revoke", block.timestamp));
        emit FileRevoked(_fileId, msg.sender, block.timestamp);
    }

    function getFile(string memory _fileId) public view
        returns (string memory, string memory, string memory, string memory, uint256, uint256, address, bool, bool, address)
    {
        require(files[_fileId].exists, "File not found");
        FileRecord memory f = files[_fileId];
        return (
            f.fileId,
            f.filename,
            f.fileHash,
            f.ipfsCID,
            f.fileSize,
            f.timestamp,
            f.owner,
            f.isRevoked,
            f.isIssuerCert,
            f.issuerAddress
        );
    }

    function getOwnerFiles(address _owner) public view returns (string[] memory) {
        return ownerFiles[_owner];
    }

    function getStats() public view returns (uint256, uint256, uint256, uint256, uint256) {
        return (totalFiles, totalVerifications, totalTamperDetected, totalRevoked, totalIssuerCerts);
    }

    function getOwner() public view returns (address) { return owner; }

    function getVerificationLogs(string memory _fileId)
        public view returns (VerificationLog[] memory)
    {
        uint count = 0;
        for (uint i = 0; i < verificationLogs.length; i++) {
            if (keccak256(bytes(verificationLogs[i].fileId)) == keccak256(bytes(_fileId))) {
                count++;
            }
        }
        VerificationLog[] memory logs = new VerificationLog[](count);
        uint j = 0;
        for (uint i = 0; i < verificationLogs.length; i++) {
            if (keccak256(bytes(verificationLogs[i].fileId)) == keccak256(bytes(_fileId))) {
                logs[j++] = verificationLogs[i];
            }
        }
        return logs;
    }

    function addUploader(address _uploader) public onlyOwner {
        authorizedUploaders[_uploader] = true;
    }

    function removeUploader(address _uploader) public onlyOwner {
        require(_uploader != owner, "Cannot remove owner");
        authorizedUploaders[_uploader] = false;
    }

    function addIssuer(address _issuer) public onlyOwner {
        require(_issuer != address(0), "Invalid issuer");
        authorizedIssuers[_issuer] = true;
        emit IssuerAuthorized(_issuer, msg.sender);
    }

    function removeIssuer(address _issuer) public onlyOwner {
        require(_issuer != owner, "Cannot remove owner");
        authorizedIssuers[_issuer] = false;
        emit IssuerRevoked(_issuer, msg.sender);
    }

    function isAuthorizedIssuer(address _addr) public view returns (bool) {
        return authorizedIssuers[_addr];
    }

    function isAuthorizedUploader(address _addr) public view returns (bool) {
        return authorizedUploaders[_addr];
    }
}