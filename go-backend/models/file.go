package models

import "time"

// FileRecord represents a document record in PostgreSQL documents table.
type FileRecord struct {
	ID            int        `json:"id"`
	FileID        string     `json:"fileId"`
	PublicID      string     `json:"publicId"`
	Filename      string     `json:"fileName"`
	FileExtension string     `json:"fileExtension"`
	OriginalHash  string     `json:"originalHash"`
	EncryptedURL  string     `json:"encryptedUrl"`
	IpfsCID       string     `json:"ipfsCID"`
	FileSize      int64      `json:"fileSize"`
	MimeType      string     `json:"mimeType"`
	BackupPath    string     `json:"backupPath"`
	VaultPath     string     `json:"vaultPath"`
	TamperedPath  string     `json:"tamperedPath"`
	TamperedCID   string     `json:"tamperedCID"`
	ExtractedText string     `json:"extractedText"`
	TamperedText  string     `json:"tamperedText"`
	WalletAddress string     `json:"walletAddress"`
	TxHash        string     `json:"txHash"`
	BlockNumber   uint64     `json:"blockNumber"`
	Status        string     `json:"status"` // pending, valid, tampered, archived, revoked, unverified, hash_mismatch, not_registered
	IsRevoked     bool       `json:"isRevoked"`
	IsArchived    bool       `json:"isArchived"`
	ArchivedAt    *time.Time `json:"archivedAt"`
	Visibility    string     `json:"visibility"` // private, public, shared
	SharedWith    []string   `json:"sharedWith"`
	ExpiryDate    *time.Time `json:"expiryDate"`
	Version       int        `json:"version"`
	UploadedAt    time.Time  `json:"uploadedAt"`
	VerifiedAt    *time.Time `json:"verifiedAt"`
	UpdatedAt     *time.Time `json:"updatedAt"`

	// ── On-chain verification fields ──
	ChainStatus      string     `json:"chainStatus"`
	ChainOwner       string     `json:"chainOwner"`
	ChainSigner      string     `json:"chainSigner"`
	ChainTimestamp   uint64     `json:"chainTimestamp"`
	ChainIPFSCID     string     `json:"chainIPFSCID"`
	ChainBlockNumber uint64     `json:"chainBlockNumber"`
	ChainBlockHash   string     `json:"chainBlockHash"`
	ChainTxHash      string     `json:"chainTxHash"`
	ChainVerifiedAt  *time.Time `json:"chainVerifiedAt"`
	ChainError       string     `json:"chainError"`

	// ── Issuer / authenticity fields ──
	IsIssuerCert   bool      `json:"isIssuerCert"`
	IssuerAddress  string    `json:"issuerAddress"`
	IssuerName     string    `json:"issuerName"`
	SelfRegistered bool      `json:"selfRegistered"`
	CreatedAt      time.Time `json:"createdAt"`

	// ── Hybrid Registry V2 fields ──
	RegistryVersion   string `json:"registryVersion"`
	ChainID           uint64 `json:"chainId"`
	ContractAddress   string `json:"contractAddress"`
	ProofID           string `json:"proofId"`
	RegistrantAddress string `json:"registrantAddress"`
	RegistrationMode  string `json:"registrationMode"` // personal | institutional
	CertificateID     string `json:"certificateId"`
	RecipientAddress  string `json:"recipientAddress"`
	IssuerActive      bool   `json:"issuerActive"`
}

// DocumentVersion represents a row in document_versions table.
type DocumentVersion struct {
	ID          int       `json:"id"`
	DocumentID  int       `json:"documentId"`
	Version     int       `json:"version"`
	Hash        string    `json:"hash"`
	Timestamp   time.Time `json:"timestamp"`
	StoragePath string    `json:"storagePath"`
	TxHash      string    `json:"txHash"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AuditLog represents a row in audit_logs table.
type AuditLog struct {
	ID            int       `json:"id"`
	LogID         string    `json:"logId"`
	FileID        string    `json:"fileId"`
	FileName      string    `json:"fileName"`
	WalletAddress string    `json:"walletAddress"`
	EventType     string    `json:"eventType"`
	TxHash        string    `json:"txHash"`
	BlockNumber   uint64    `json:"blockNumber"`
	Timestamp     time.Time `json:"timestamp"`
	Details       string    `json:"details"`
}

// Stats represents dashboard statistics.
type Stats struct {
	Total    int64 `json:"total"`
	Secure   int64 `json:"secure"`
	Tampered int64 `json:"tampered"`
	Archived int64 `json:"archived"`
	Pending  int64 `json:"pending"`
}

// AuthNonce represents a single-use EIP-4361 nonce.
type AuthNonce struct {
	ID        int       `json:"id"`
	Address   string    `json:"address"`
	Nonce     string    `json:"nonce"`
	ExpiresAt time.Time `json:"expiresAt"`
	Consumed  bool      `json:"consumed"`
	CreatedAt time.Time `json:"createdAt"`
}

// AuthSession represents an active JWT session.
type AuthSession struct {
	ID        int       `json:"id"`
	Address   string    `json:"address"`
	TokenHash string    `json:"tokenHash"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	ChainID   uint64    `json:"chainId"`
}

// Notification represents a row in notifications table.
type Notification struct {
	ID         int       `json:"id"`
	UserWallet string    `json:"userWallet"`
	Message    string    `json:"message"`
	Type       string    `json:"type"`
	FileID     string    `json:"fileId"`
	Read       bool      `json:"read"`
	CreatedAt  time.Time `json:"createdAt"`
}

// VerificationHistory represents a row in verification_history table.
type VerificationHistory struct {
	ID            int       `json:"id"`
	DocumentID    *int      `json:"documentId"`
	FileID        string    `json:"fileId"`
	Filename      string    `json:"filename"`
	WalletAddress string    `json:"walletAddress"`
	OriginalHash  string    `json:"originalHash"`
	TamperedHash  string    `json:"tamperedHash"`
	OriginalSize  int64     `json:"originalSize"`
	TamperedSize  int64     `json:"tamperedSize"`
	DetectedAt    time.Time `json:"detectedAt"`
	ChainState    string    `json:"chainState"`
	DiffData      string    `json:"diffData"`
	IsTampered    bool      `json:"isTampered"`
}

// CertificateBatch represents a registered Merkle batch.
type CertificateBatch struct {
	ID           int       `json:"id"`
	BatchID      string    `json:"batchId"`
	RootHash     string    `json:"rootHash"`
	IssuerAddress string   `json:"issuerAddress"`
	DocCount     int       `json:"docCount"`
	ChainStatus  string    `json:"chainStatus"`
	TxHash       string    `json:"txHash"`
	BlockNumber  int64     `json:"blockNumber"`
	Revoked      bool      `json:"revoked"`
	RevokedAt    *time.Time `json:"revokedAt"`
	RevokedBy    string    `json:"revokedBy"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// BatchDocument represents a document inside a Merkle batch.
type BatchDocument struct {
	ID           int       `json:"id"`
	BatchID      string    `json:"batchId"`
	DocHash      string    `json:"docHash"`
	CertID       string    `json:"certId"`
	IssuerAddress string   `json:"issuerAddress"`
	MerkleProof  []string  `json:"merkleProof"`
	LeafHash     string    `json:"leafHash"`
	Revoked      bool      `json:"revoked"`
	RevokedAt    *time.Time `json:"revokedAt"`
	CreatedAt    time.Time `json:"createdAt"`
}

// BatchMembershipResult is the outcome of a membership verification.
type BatchMembershipResult struct {
	Valid    bool   `json:"valid"`
	Member   bool   `json:"member"`
	Revoked  bool   `json:"revoked"`
	BatchID  string `json:"batchId"`
	DocHash  string `json:"docHash"`
	RootHash string `json:"rootHash"`
	State    string `json:"state"` // verified, revoked, not_registered, not_member, batch_revoked
}
