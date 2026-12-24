package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

// VerifyFile — POST /api/verify (authenticated)
// Verifies document integrity against PostgreSQL AND on-chain records.
// Returns meaningful verification states: VERIFIED, HASH_MISMATCH, REVOKED,
// NOT_REGISTERED, PENDING, UNVERIFIED, NETWORK_UNAVAILABLE.
// Never reports blockchain success when RPC fails.
func VerifyFile(c *gin.Context) {
	wallet := walletAddressFromContext(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File missing"})
		return
	}
	defer file.Close()

	fileId := strings.TrimSpace(c.PostForm("fileId"))

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read file"})
		return
	}

	// ── 1. SHA-256 hash ──
	newHash := strings.ToLower(utils.GenerateSHA256FromBytes(fileBytes))

	// ── 2. PostgreSQL fetch ──
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var record models.FileRecord
	var sharedWith []string
	dbFound := true

	var scanErr error
	if fileId != "" && fileId != "undefined" && fileId != "null" {
		scanErr = database.QueryRow(ctx,
			`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
				COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
				COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
				COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
				visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
				updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
				COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
				chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
				self_registered, created_at
			 FROM documents WHERE file_id = $1`,
			fileId).Scan(
			&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
			&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
			&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
			&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
			&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
			&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
			&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
			&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
			&record.SelfRegistered, &record.CreatedAt)
	} else {
		// Try by hash
		scanErr = database.QueryRow(ctx,
			`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
				COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
				COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
				COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
				visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
				updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
				COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
				chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
				self_registered, created_at
			 FROM documents WHERE original_hash = $1`,
			newHash).Scan(
			&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
			&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
			&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
			&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
			&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
			&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
			&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
			&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
			&record.SelfRegistered, &record.CreatedAt)
		if scanErr != nil {
			scanErr = database.QueryRow(ctx,
				`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
					COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
					COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
					COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
					visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
					updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
					COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
					chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
					self_registered, created_at
				 FROM documents WHERE original_hash = $1`,
				"0x"+newHash).Scan(
				&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
				&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
				&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
				&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
				&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
				&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
				&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
				&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
				&record.SelfRegistered, &record.CreatedAt)
			if scanErr != nil {
				scanErr = database.QueryRow(ctx,
					`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
						COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
						COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
						COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
						visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
						updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
						COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
						chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
						self_registered, created_at
					 FROM documents WHERE filename = $1`,
					header.Filename).Scan(
					&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
					&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
					&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
					&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
					&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
					&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
					&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
					&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
					&record.SelfRegistered, &record.CreatedAt)
			}
		}
	}
	if scanErr != nil {
		if scanErr == pgx.ErrNoRows {
			dbFound = false
		} else {
			log.Printf("❌ PostgreSQL query error: %v", scanErr)
			dbFound = false
		}
	}

	record.SharedWith = sharedWith

	dbHash := ""
	storedSize := int64(0)
	if dbFound {
		dbHash = strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x"))
		storedSize = record.FileSize
		if fileId == "" {
			fileId = record.FileID
		}
	}

	// ── 3. DB-level integrity decision ──
	var dbStatus string
	switch {
	case !dbFound:
		dbStatus = "NOT_REGISTERED"
	case newHash == dbHash:
		dbStatus = "VALID"
	default:
		dbStatus = "TAMPERED"
	}

	// ── 4. On-chain verification (authoritative, not PostgreSQL sole source of truth) ──
	chainResult := &utils.ChainVerificationResult{
		State:   utils.UNVERIFIED,
		Network: "ethereum",
	}

	rpcURL := os.Getenv("RPC_URL")
	registryAddr := os.Getenv("FILE_REGISTRY_ADDRESS")
	vaultAddr := os.Getenv("CRYPTO_VAULT_ADDRESS")

	if rpcURL != "" && registryAddr != "" {
		reader, err := utils.NewFileRegistryReader(rpcURL, registryAddr)
		if err != nil {
			chainResult.State = utils.NETWORK_UNAVAILABLE
			chainResult.Error = fmt.Sprintf("RPC connection failed: %v", err)
			log.Printf("⚠️ On-chain verification unavailable: %v", err)
		} else {
			defer reader.Close()
			cvResult, err := reader.VerifyHash(newHash)
			if err != nil {
				chainResult.State = utils.NETWORK_UNAVAILABLE
				chainResult.Error = fmt.Sprintf("RPC call failed: %v", err)
				log.Printf("⚠️ On-chain verification RPC error: %v", err)
			} else {
				chainResult = cvResult
				log.Printf("[ON-CHAIN] hash=%s state=%s exists=%v valid=%v",
					newHash[:16], chainResult.State, chainResult.Exists, chainResult.Valid)
			}
		}
	} else {
		chainResult.State = utils.NETWORK_UNAVAILABLE
		chainResult.Error = "RPC_URL or FILE_REGISTRY_ADDRESS not configured"
	}

	// ── 5. Also check CryptoVault for revocation status ──
	if rpcURL != "" && vaultAddr != "" && fileId != "" {
		vaultReader, err := utils.NewCryptoVaultReader(rpcURL, vaultAddr)
		if err == nil {
			defer vaultReader.Close()
			exists, isMatch, _, isRevoked, err := vaultReader.VerifyFileOnCryptoVault(fileId, newHash)
			if err == nil {
				if isRevoked {
					chainResult.State = utils.REVOKED
				} else if !exists {
					if chainResult.State == utils.VERIFIED {
						chainResult.State = utils.NOT_REGISTERED
					}
				} else if !isMatch {
					chainResult.State = utils.HASH_MISMATCH
				} else if chainResult.State == utils.VERIFIED {
					chainResult.State = utils.VERIFIED
				}
			}
		}
	}

	// ── 6. Combined decision ──
	var finalStatus, message string
	var isMatch bool

	// A file revoked in the database (owner revocation) is REVOKED regardless of on-chain state,
	// because the backend revocation path records the revocation in the DB (RevokeFile) and the
	// backend may not hold a signer to submit an on-chain revoke transaction.
	switch {
	case record.IsRevoked:
		finalStatus = "REVOKED"
		isMatch = false
		message = "🔒 File has been revoked"
	case dbStatus == "TAMPERED":
		finalStatus = "TAMPERED"
		isMatch = false
		message = "❌ File has been modified — tampering detected"
	case dbStatus == "NOT_REGISTERED":
		switch chainResult.State {
		case utils.VERIFIED:
			finalStatus = "VERIFIED"
			isMatch = true
			message = "✅ File verified on-chain (not in local DB)"
		case utils.NOT_REGISTERED:
			finalStatus = "NOT_REGISTERED"
			isMatch = false
			message = "🚫 File not found in registry"
		case utils.REVOKED:
			finalStatus = "REVOKED"
			isMatch = false
			message = "🔒 File has been revoked"
		case utils.NETWORK_UNAVAILABLE:
			finalStatus = "NETWORK_UNAVAILABLE"
			isMatch = false
			message = "⚠️ Blockchain unavailable — cannot verify"
		default:
			finalStatus = "UNVERIFIED"
			isMatch = false
			message = "⚠️ Verification inconclusive"
		}
	case dbStatus == "VALID":
		switch chainResult.State {
		case utils.VERIFIED:
			finalStatus = "VERIFIED"
			isMatch = true
			message = "✅ File authentic — verified on-chain and in registry"
		case utils.HASH_MISMATCH:
			finalStatus = "HASH_MISMATCH"
			isMatch = false
			message = "⚠️ Hash mismatch between local record and blockchain"
		case utils.REVOKED:
			finalStatus = "REVOKED"
			isMatch = false
			message = "🔒 File has been revoked on-chain"
		case utils.NOT_REGISTERED:
			finalStatus = "VALID"
			isMatch = true
			message = "✅ File authentic (local registry) — not on-chain"
		case utils.NETWORK_UNAVAILABLE:
			finalStatus = "VALID"
			isMatch = true
			message = "✅ File authentic (local registry) — blockchain unavailable"
		case utils.PENDING:
			finalStatus = "PENDING"
			isMatch = true
			message = "⏳ File registered — awaiting blockchain confirmation"
		default:
			finalStatus = "UNVERIFIED"
			isMatch = true
			message = "⚠️ Verification inconclusive"
		}
	}

	// ── 7. Diff for tampered files ──
	var diffResult gin.H
	if finalStatus == "TAMPERED" && dbFound {
		diffResult = generateFileDiffFromIPFS(record, fileBytes, header.Filename)
	}

	// ── 8. Update PostgreSQL record ──
	now := time.Now()
	if dbFound {
		err := database.Exec(ctx,
			`UPDATE documents SET status = $1, verified_at = $2, chain_status = $3,
				chain_owner = $4, chain_signer = $5, chain_timestamp = $6,
				chain_ipfs_cid = $7, chain_block_number = $8, chain_block_hash = $9,
				chain_tx_hash = $10, chain_verified_at = $11, chain_error = $12,
				is_revoked = $13, updated_at = $2
			 WHERE file_id = $14`,
			strings.ToLower(finalStatus), now, string(chainResult.State),
			chainResult.Owner, chainResult.Signer, chainResult.Timestamp,
			chainResult.IPFSCID, chainResult.BlockNumber, chainResult.BlockHash,
			chainResult.TxHash, now, chainResult.Error,
			chainResult.State == utils.REVOKED, record.FileID)
		if err != nil {
			log.Printf("❌ Failed to update verification record: %v", err)
		}

		if finalStatus == "TAMPERED" {
			// Insert into verification_history (replaces tamper_logs)
			err = database.Exec(ctx,
				`INSERT INTO verification_history (document_id, file_id, filename, wallet_address,
					original_hash, tampered_hash, original_size, tampered_size, detected_at,
					chain_state, diff_data, is_tampered)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), $9, $10, TRUE)`,
				record.ID, record.FileID, record.Filename, record.WalletAddress,
				dbHash, newHash, storedSize, header.Size, chainResult.State, diffToJSON(diffResult))
			if err != nil {
				log.Printf("❌ Failed to insert verification history: %v", err)
			}

			// Persist the tampered (modified) document for forensic comparison.
			ext := strings.ToLower(filepath.Ext(header.Filename))
			tamperedText := ""
			if ext == ".docx" {
				if t, e := utils.ExtractDocxTextFromBytes(fileBytes); e == nil {
					tamperedText = t
				} else {
					log.Printf("[Verify] Warning: failed to extract tampered DOCX text for %s: %v", record.FileID, e)
				}
			} else if utils.IsTextFile(ext) {
				tamperedText = string(fileBytes)
			}

			// Always persist tampered text (production-safe) even when local disk/IPFS is unavailable.
			if tamperedText != "" {
				if uErr := database.Exec(ctx,
					`UPDATE documents SET tampered_text = $1, updated_at = NOW() WHERE file_id = $2`,
					tamperedText, record.FileID); uErr != nil {
					log.Printf("Failed to persist tampered_text for %s: %v", record.FileID, uErr)
				}
			}

			// Save tampered file locally (dev mode)
			tamperedStoragePath := ""
			if utils.IsLocal() {
				os.MkdirAll("tampered", 0755)
				cleanName := strings.ReplaceAll(header.Filename, " ", "_")
				tamperedPath := filepath.Join("tampered", record.FileID+"_"+cleanName)
				if writeErr := os.WriteFile(tamperedPath, fileBytes, 0644); writeErr == nil {
					tamperedStoragePath = tamperedPath
					if uErr := database.Exec(ctx,
						`UPDATE documents SET tampered_path = $1, updated_at = NOW() WHERE file_id = $2`,
						tamperedPath, record.FileID); uErr != nil {
						log.Printf("Failed to update tampered_path for %s: %v", record.FileID, uErr)
					}
				} else {
					log.Printf("Failed to write tampered file for %s: %v", record.FileID, writeErr)
				}
			}

			// Upload tampered file to IPFS for production access
			if !utils.IsLocal() || record.IpfsCID != "" {
				encTamp, encErr := utils.EncryptAES(fileBytes)
				if encErr != nil {
					log.Printf("[Verify] Warning: failed to encrypt tampered file for IPFS upload (%s): %v", record.FileID, encErr)
				} else {
					_, tampCID, uploadErr := utils.UploadToPinata(encTamp, "tampered_"+record.Filename)
					if uploadErr == nil {
						if uErr := database.Exec(ctx,
							`UPDATE documents SET tampered_cid = $1, updated_at = NOW() WHERE file_id = $2`,
							tampCID, record.FileID); uErr != nil {
							log.Printf("Failed to update tampered_cid for %s: %v", record.FileID, uErr)
						} else {
							log.Printf("[Verify] Tampered file uploaded to IPFS: %s", tampCID)
						}
					} else {
						log.Printf("[Verify] Warning: tampered IPFS upload failed for %s: %v", record.FileID, uploadErr)
					}
				}
			}

			// Create document_versions record (version 2 = modified copy). Best-effort.
			if tamperedStoragePath == "" {
				tamperedStoragePath = record.TamperedPath
			}
			if uErr := database.Exec(ctx,
				`INSERT INTO document_versions (document_id, version, hash, timestamp, storage_path, tx_hash, created_at)
				 VALUES ($1, 2, $2, NOW(), $3, $4, NOW())`,
				record.ID, newHash, tamperedStoragePath, ""); uErr != nil {
				log.Printf("[Verify] Warning: could not insert tampered document version for %s: %v", record.FileID, uErr)
			}
		}

		// Notifications
		switch finalStatus {
		case "VERIFIED", "VALID":
			if wallet != "" {
				NotifyVerifyValid(record.WalletAddress, record.Filename, record.FileID)
			}
		case "TAMPERED":
			if wallet != "" {
				NotifyTamperDetected(record.WalletAddress, record.Filename, record.FileID)
			}
		case "REVOKED":
			if wallet != "" {
				NotifyRevoked(record.WalletAddress, record.Filename, record.FileID)
			}
		}

		LogAudit(wallet, record.FileID, record.Filename, "FILE_VERIFIED",
			record.TxHash, record.BlockNumber,
			fmt.Sprintf("Result: %s | Chain: %s", finalStatus, chainResult.State))
	}

	// ── 9. Response ──
	resp := gin.H{
		"success":       true,
		"status":        finalStatus,
		"isMatch":       isMatch,
		"dbVerified":    dbFound && newHash == dbHash,
		"chainVerified": chainResult.State == utils.VERIFIED,
		"chainState":    string(chainResult.State),
		"currentHash":   newHash,
		"originalHash":  dbHash,
		"message":       message,
		"fileId":        fileId,
		"filename":      record.Filename,
		"fileName":      record.Filename,
		"txHash":        record.TxHash,
		"chainTxHash":   chainResult.TxHash,
		"walletAddress": record.WalletAddress,
		"uploadedAt":    record.UploadedAt,
		"ipfsCID":       record.IpfsCID,
		"chainOwner":    chainResult.Owner,
		"chainSigner":   chainResult.Signer,
		"chainError":    chainResult.Error,
		"network":       chainResult.Network,
	}
	if comparison := buildComparison(dbFound, dbHash, newHash, storedSize, header.Size); comparison != nil {
		resp["comparison"] = comparison
	}
	if diffResult != nil {
		resp["diff"] = diffResult
	}

	c.JSON(http.StatusOK, resp)
}

// VerifyByHash — POST /api/verify-hash (private verification, no file bytes)
// Verifies a client-supplied SHA-256 hash against DB and on-chain records.
// Used by the privacy-preserving "Private Verification" mode: the browser
// computes SHA-256 locally and sends ONLY the hash + optional reference.
// The server never trusts a client-supplied hash as proof of contents of a
// file uploaded for storage; this endpoint only ever reads DB/chain state.
func VerifyByHash(c *gin.Context) {
	wallet := walletAddressFromContext(c)

	var body struct {
		Hash   string `json:"hash" binding:"required"`
		FileID string `json:"fileId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	newHash := strings.ToLower(strings.TrimPrefix(body.Hash, "0x"))
	if len(newHash) != 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SHA-256 hash (expect 64 hex)"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// DB lookup by hash (or by fileId if provided).
	var record models.FileRecord
	var sharedWith []string
	dbFound := true
	var scanErr error

	if body.FileID != "" && body.FileID != "undefined" && body.FileID != "null" {
		scanErr = database.QueryRow(ctx,
			`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
				COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
				COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
				COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
				visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
				updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
				COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
				chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
				self_registered, created_at
			 FROM documents WHERE file_id = $1`,
			body.FileID).Scan(
			&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
			&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
			&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
			&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
			&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
			&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
			&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
			&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
			&record.SelfRegistered, &record.CreatedAt)
	} else {
		scanErr = database.QueryRow(ctx,
			`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
				COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
				COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
				COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
				visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
				updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
				COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
				chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
				self_registered, created_at
			 FROM documents WHERE original_hash = $1 OR original_hash = $2`,
			newHash, "0x"+newHash).Scan(
			&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
			&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
			&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
			&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
			&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
			&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
			&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
			&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
			&record.SelfRegistered, &record.CreatedAt)
	}
	record.SharedWith = sharedWith
	if scanErr != nil {
		if scanErr == pgx.ErrNoRows {
			dbFound = false
		} else {
			log.Printf("❌ VerifyByHash DB query error: %v", scanErr)
			dbFound = false
		}
	}

	dbHash := ""
	if dbFound {
		dbHash = strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x"))
	}

	var finalStatus, message string
	isMatch := false
	switch {
	case !dbFound:
		finalStatus = "NOT_REGISTERED"
		message = "🚫 File not found in registry"
	case record.IsRevoked:
		finalStatus = "REVOKED"
		message = "🔒 File has been revoked"
	case newHash == dbHash:
		finalStatus = "VERIFIED"
		isMatch = true
		message = "✅ File authentic — hash matches registry"
	default:
		finalStatus = "HASH_MISMATCH"
		isMatch = false
		message = "❌ Hash does not match registered record"
	}

	_ = wallet
	c.JSON(http.StatusOK, gin.H{
		"success":      true,
		"mode":         "private",
		"status":       finalStatus,
		"isMatch":      isMatch,
		"currentHash":  newHash,
		"originalHash": dbHash,
		"fileId":       record.FileID,
		"filename":     record.Filename,
		"message":      message,
	})
}
// diffToJSON converts a gin.H diff result to JSON string for storage.
func diffToJSON(diffResult gin.H) string {
	if diffResult == nil {
		return "{}"
	}
	b, err := json.Marshal(diffResult)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// buildComparison creates a size comparison object.
func buildComparison(dbFound bool, dbHash, newHash string, storedSize, currentSize int64) gin.H {
	if !dbFound {
		return nil
	}
	sizeChanged := storedSize != currentSize
	comparison := gin.H{
		"sizeMatch":        !sizeChanged,
		"originalFileSize": storedSize,
		"currentFileSize":  currentSize,
		"hashMatch":        dbHash == newHash,
	}
	if sizeChanged {
		comparison["auditMessage"] = fmt.Sprintf("File size changed from %.1f KB to %.1f KB",
			float64(storedSize)/1024, float64(currentSize)/1024)
	} else {
		comparison["auditMessage"] = "File content modified (same size, different hash)"
	}
	return comparison
}

// ── generateFileDiffFromIPFS — Fetch original from IPFS for diff ──
func generateFileDiffFromIPFS(record models.FileRecord, currentBytes []byte, filename string) gin.H {
	ext := strings.ToLower(filepath.Ext(filename))
	textTypes := map[string]bool{
		".txt": true, ".json": true, ".js": true, ".jsx": true,
		".ts": true, ".go": true, ".py": true, ".java": true,
		".html": true, ".css": true, ".md": true, ".csv": true,
		".yaml": true, ".yml": true, ".sh": true, ".sql": true,
	}

	if !textTypes[ext] && ext != ".docx" {
		return gin.H{"available": false, "message": fmt.Sprintf("Diff not available for %s", ext)}
	}

	origBytes, err := readOriginalBytes(record)
	if err != nil {
		return gin.H{"available": false, "message": "Original not available: " + err.Error()}
	}

	var origText, currText string
	if ext == ".docx" {
		origText, _ = utils.ExtractDocxTextFromBytes(origBytes)
		currText, _ = utils.ExtractDocxTextFromBytes(currentBytes)
	} else {
		origText = string(origBytes)
		currText = string(currentBytes)
	}

	origLines := splitTextLines(origText)
	currLines := splitTextLines(currText)

	changes := []gin.H{}
	added, removed, modified := 0, 0, 0

	maxLines := len(origLines)
	if len(currLines) > maxLines {
		maxLines = len(currLines)
	}

	for i := 0; i < maxLines && len(changes) < 50; i++ {
		orig := ""
		curr := ""
		if i < len(origLines) {
			orig = origLines[i]
		}
		if i < len(currLines) {
			curr = currLines[i]
		}
		if orig == curr {
			continue
		}

		lineNum := i + 1
		if orig == "" {
			changes = append(changes, gin.H{"line": lineNum, "type": "added", "before": "", "after": curr})
			added++
		} else if curr == "" {
			changes = append(changes, gin.H{"line": lineNum, "type": "removed", "before": orig, "after": ""})
			removed++
		} else {
			changes = append(changes, gin.H{"line": lineNum, "type": "modified", "before": orig, "after": curr})
			modified++
		}
	}

	return gin.H{
		"available":    true,
		"originalText": origText,
		"currentText":  currText,
		"changes":      changes,
		"summary": gin.H{
			"totalChanges":  len(changes),
			"addedLines":    added,
			"removedLines":  removed,
			"modifiedLines": modified,
			"originalLines": len(origLines),
			"currentLines":  len(currLines),
		},
	}
}

func splitTextLines(text string) []string {
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}
