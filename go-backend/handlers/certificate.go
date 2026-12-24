package handlers

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jung-kurt/gofpdf"
	"github.com/skip2/go-qrcode"

	"cryptovault/database"
	"cryptovault/models"
)

func DownloadCertificate(c *gin.Context) {
	fileID := c.Param("id")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var record models.FileRecord
	var sharedWith []string
	err := database.QueryRow(ctx,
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
		fileID).Scan(
		&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
		&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
		&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
		&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
		&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
		&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
		&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
		&record.SelfRegistered, &record.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}
	record.SharedWith = sharedWith

	// ── PDF Generate ──
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()

	// Header
	pdf.SetFillColor(20, 20, 25)
	pdf.Rect(0, 0, 210, 40, "F")

	pdf.SetFont("Arial", "B", 24)
	pdf.SetTextColor(255, 255, 255)
	pdf.Text(10, 25, "CryptoVault Integrity Certificate")

	pdf.SetFont("Arial", "I", 10)
	pdf.Text(10, 32, "Enterprise-Grade Document Verification")

	// Content
	pdf.SetTextColor(50, 50, 50)
	pdf.SetY(50)
	pdf.SetFont("Arial", "B", 14)
	pdf.Cell(0, 10, "Document Details")
	pdf.Ln(10)

	pdf.SetFont("Arial", "", 11)
	pdf.Cell(40, 8, "Filename:")
	pdf.Cell(0, 8, record.Filename)
	pdf.Ln(8)

	pdf.Cell(40, 8, "File ID:")
	pdf.Cell(0, 8, record.FileID)
	pdf.Ln(8)

	pdf.Cell(40, 8, "Seal Date:")
	pdf.Cell(0, 8, record.UploadedAt.Format("02 Jan 2006, 15:04:05 MST"))
	pdf.Ln(10)

	// Blockchain Proof
	pdf.SetFont("Arial", "B", 14)
	pdf.Cell(0, 10, "Blockchain Proof of Integrity")
	pdf.Ln(10)

	pdf.SetFont("Courier", "", 9)
	pdf.SetFillColor(245, 245, 245)

	pdf.Cell(0, 6, "Digital Fingerprint (SHA-256):")
	pdf.Ln(6)
	pdf.MultiCell(190, 6, record.OriginalHash, "1", "L", true)
	pdf.Ln(4)

	pdf.Cell(0, 6, "Transaction Hash (Ethereum Sepolia):")
	pdf.Ln(6)
	pdf.MultiCell(190, 6, record.TxHash, "1", "L", true)
	pdf.Ln(10)

	// QR Code (Scan to Verify)
	verifyURL := fmt.Sprintf("http://localhost:3000/verify-public?fileId=%s&publicId=%s", record.FileID, record.PublicID)
	qrBytes, _ := qrcode.Encode(verifyURL, qrcode.Medium, 256)

	pdf.RegisterImageOptionsReader("qr", gofpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(qrBytes))

	pdf.SetY(180)
	pdf.ImageOptions("qr", 75, pdf.GetY(), 60, 60, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")

	pdf.SetY(240)
	pdf.SetFont("Arial", "B", 10)
	pdf.CellFormat(190, 10, "Scan to Verify Authenticity", "0", 0, "C", false, 0, "")

	pdf.SetY(260)
	pdf.SetFont("Arial", "I", 8)
	pdf.SetTextColor(150, 150, 150)
	pdf.CellFormat(190, 10, "This document is cryptographically sealed and verified on the blockchain. Any modification will invalidate this proof.", "0", 0, "C", false, 0, "")

	// Finalize
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", "attachment; filename=Certificate_"+record.Filename+".pdf")

	err = pdf.Output(c.Writer)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "PDF generate failed"})
	}
}
