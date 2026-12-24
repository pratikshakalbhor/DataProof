package routes

import (
	"cryptovault/auth"
	"cryptovault/handlers"
	"cryptovault/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers all API routes with authentication and authorization.
func RegisterRoutes(r *gin.Engine, sm *auth.SessionManager) {
	api := r.Group("/api")

	// ──────────────────────────────────────────────
	// PUBLIC ROUTES (no authentication required)
	// ──────────────────────────────────────────────
	api.GET("/public/verify/:id", handlers.PublicVerify)

	// ──────────────────────────────────────────────
	// AUTHENTICATION ROUTES
	// ──────────────────────────────────────────────
	authGroup := api.Group("/auth")
	{
		authGroup.POST("/nonce", handlers.AuthNonce)
		authGroup.POST("/verify", handlers.AuthVerify)
		authGroup.POST("/logout", middleware.AuthMiddleware(sm), handlers.AuthLogout)
		authGroup.GET("/session", middleware.AuthMiddleware(sm), handlers.AuthSession)
	}

	// ──────────────────────────────────────────────
	// AUTHENTICATED ROUTES (JWT required)
	// ──────────────────────────────────────────────
	secured := api.Group("")
	secured.Use(middleware.AuthMiddleware(sm))
	secured.Use(middleware.RequireWallet())
	{
		// Upload & Verify
		secured.POST("/upload", handlers.UploadFile)
		secured.POST("/verify", handlers.VerifyFile)
		secured.POST("/verify-hash", handlers.VerifyByHash)

		// Blockchain seal/confirm
		secured.POST("/seal", handlers.SealTransaction)
		secured.POST("/confirm-tx", handlers.ConfirmTransaction)

		// Stats & Dashboard
		secured.GET("/stats", handlers.GetStats)
		secured.GET("/dashboard", handlers.GetStats)

		// Notifications
		secured.GET("/notifications", handlers.GetNotifications)
		secured.PUT("/notifications/read", handlers.MarkNotificationsRead)
		secured.POST("/notifications", handlers.CreateNotificationAPI)

		// Files — owner-scoped
		secured.GET("/files", handlers.GetAllFiles)
		secured.GET("/files/trash/all", handlers.GetTrashFiles)
		secured.GET("/files/archive/all", handlers.GetArchivedFiles)

		// Files — parameterized with resource ownership check
		secured.GET("/files/:id", middleware.ResourceOwner("file"), handlers.GetFileByID)
		secured.GET("/files/:id/download", middleware.ResourceOwner("file"), handlers.DownloadOriginal)
		secured.GET("/files/:id/download-modified", middleware.ResourceOwner("file"), handlers.DownloadModified)
		secured.GET("/files/:id/versions", middleware.ResourceOwner("file"), handlers.GetFileVersions)
		secured.GET("/files/:id/certificate", middleware.ResourceOwner("file"), handlers.DownloadCertificate)
		secured.PUT("/files/:id/revoke", middleware.ResourceOwner("file"), handlers.RevokeFile)
		secured.PUT("/files/:id/visibility", middleware.ResourceOwner("file"), handlers.UpdateVisibility)
		secured.PUT("/files/:id/archive", middleware.ResourceOwner("file"), handlers.ArchiveFile)
		secured.PATCH("/files/:id/tx", middleware.ResourceOwner("file"), handlers.UpdateTxHash)
		secured.DELETE("/files/:id", middleware.ResourceOwner("file"), handlers.TrashFile)
		secured.POST("/files/:id/untrash", middleware.ResourceOwner("file"), handlers.RestoreFromTrash)
		secured.POST("/files/:id/restore-archive", middleware.ResourceOwner("file"), handlers.RestoreFromArchive)
		secured.DELETE("/files/:id/permanent", middleware.ResourceOwner("file"), handlers.PermanentDeleteFile)

		// Restore
		secured.POST("/restore/:fileId", middleware.ResourceOwner("file"), handlers.ForensicRestore)
		secured.POST("/restore/:fileId/reattach-original", middleware.ResourceOwner("file"), handlers.ReattachOriginal)

		// Forensic
		secured.GET("/file/forensic-compare/:fileId", middleware.ResourceOwner("file"), handlers.ForensicCompare)
		secured.POST("/file/forensic-compare/:fileId", middleware.ResourceOwner("file"), handlers.ForensicCompareWithUpload)

		// Merkle batch registration & verification (issuer-only)
		secured.POST("/batches/prepare", handlers.PrepareBatch)
		secured.POST("/batches/confirm-tx", handlers.ConfirmBatchTx)
		secured.GET("/batches", handlers.ListBatches)
		secured.GET("/batches/:batchId", handlers.GetBatch)
		secured.GET("/batches/verify/:batchId/:docHash", handlers.VerifyBatchMembership)
		secured.POST("/batches/:batchId/revoke", handlers.RevokeBatch)
		secured.POST("/batches/:batchId/certificates/:docHash/revoke", handlers.RevokeBatchCertificate)

		// Public logs (read-only, no sensitive data)
		secured.GET("/tamper-logs", handlers.GetTamperLogs)
		secured.GET("/audit-logs", handlers.GetAuditLogs)
	}
}
