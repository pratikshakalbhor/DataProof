package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	"cryptovault/auth"
	"cryptovault/config"
	"cryptovault/database"
	"cryptovault/handlers"
	"cryptovault/routes"
	"cryptovault/utils"
)

func main() {
	// ── 1. Load .env ──
	if err := godotenv.Load(); err != nil {
		log.Println("⚠️ .env not found, using system environment variables")
	}

	// ── 2. Load and validate configuration ──
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("❌ Configuration error: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("❌ Configuration validation failed: %v", err)
	}

	log.Println("✅ Configuration loaded and validated")
	for k, v := range cfg.Redacted() {
		log.Printf("   %s: %s", k, v)
	}

	// ── 2b. Startup blockchain RPC & contract validation ──
	if cfg.RPCURL != "" {
		reachable, bcErr := utils.ValidateBlockchainStartup(cfg.RPCURL, cfg.CryptoVaultAddress, cfg.ChainID)
		if bcErr != nil {
			if reachable {
				log.Fatalf("❌ Blockchain startup validation failed: %v", bcErr)
			}
			log.Printf("⚠️  Blockchain RPC unreachable at startup (runtime calls will report NETWORK_UNAVAILABLE): %v", bcErr)
		} else {
			log.Printf("✅ Blockchain RPC verified (chainId=%d, v1=%s)", cfg.ChainID, cfg.CryptoVaultAddress)
		}
		if cfg.RegistryV2Address != "" {
			if _, v2Err := utils.ValidateBlockchainStartup(cfg.RPCURL, cfg.RegistryV2Address, cfg.ChainID); v2Err != nil {
				log.Printf("⚠️  RegistryV2 startup check warning: %v", v2Err)
			} else {
				log.Printf("✅ RegistryV2 verified (chainId=%d, v2=%s)", cfg.ChainID, cfg.RegistryV2Address)
			}
		}
	}

	// ── 3. Initialize encryption key (no hardcoded fallback) ──
	if err := utils.InitEncryptionKey(); err != nil {
		log.Fatalf("❌ Encryption initialization failed: %v", err)
	}
	log.Println("✅ Encryption key initialized")

	// ── 4. Connect to PostgreSQL ──
	_, err = database.ConnectDB()
	if err != nil {
		log.Fatalf("❌ Database connection failed: %v", err)
	}
	log.Println("✅ PostgreSQL connected")
	defer database.ClosePool()

	// ── 5. Initialize auth (nonce store + session manager) ──
	nonceStore := auth.NewPostgresNonceStore()
	sm := auth.NewSessionManager(cfg.JWTSecret)
	handlers.InitAuth(cfg, nonceStore, sm)
	log.Println("✅ Authentication initialized")

	// 6. Setup Gin
	ginMode := os.Getenv("GIN_MODE")
	if ginMode == "" {
		if cfg.IsLocal() {
			ginMode = gin.DebugMode
		} else {
			ginMode = gin.ReleaseMode
		}
	}
	if !cfg.IsLocal() && ginMode != gin.ReleaseMode {
		log.Printf("WARNING: non-local environment running with GIN_MODE=%s (recommended: release)", ginMode)
	}
	gin.SetMode(ginMode)

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(gin.Logger())
	r.SetTrustedProxies(nil)

	// ── 7. Restricted CORS ──
	allowedOrigin := cfg.CORSOrigin
	r.Use(func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")
		allowOrigin := allowedOrigin
		// Only reflect origin in local development. Production must use explicit CORS_ORIGIN.
		if cfg.IsLocal() && origin != "" {
			allowOrigin = origin
		}
		c.Header("Access-Control-Allow-Origin", allowOrigin)
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Wallet-Address, X-Request-ID")
		c.Header("Access-Control-Expose-Headers", "Content-Disposition, X-Request-ID")
		c.Header("Access-Control-Allow-Credentials", "true")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	// ── 8. Request ID middleware ──
	r.Use(func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if requestID == "" {
			requestID = generateRequestID()
		}
		c.Set("requestID", requestID)
		c.Header("X-Request-ID", requestID)
		c.Next()
	})

	// ── 9. Health check ──
	r.GET("/health", func(c *gin.Context) {
		schemaCtx, schemaCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, missingSchema := database.CheckSchemaReadiness(schemaCtx)
		schemaCancel()
		status := "ok"
		if !database.IsPostgresAvailable() || len(missingSchema) > 0 {
			status = "degraded"
		}
		resp := gin.H{
			"status":             status,
			"service":            "dataproof-backend",
			"postgres":           database.IsPostgresAvailable(),
			"schemaReady":        len(missingSchema) == 0,
			"chainId":            cfg.ChainID,
			"network":            utils.NetworkNameFromEnv(),
			"cryptoVaultAddress": cfg.CryptoVaultAddress,
			"registryV2Address":  cfg.RegistryV2Address,
			"version":            "2.0.0",
		}
		if len(missingSchema) > 0 {
			resp["missingSchema"] = missingSchema
		}
		c.JSON(http.StatusOK, resp)
	})

	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "DataProof Backend v2.0.0"})
	})

	// ── 10. Register routes with auth ──
	routes.RegisterRoutes(r, sm)

	// ── 11. Start server ──
	port := cfg.Port
	log.Printf("🚀 DataProof Backend starting on :%s", port)
	log.Printf("   Environment: %s", cfg.Env)
	log.Printf("   CORS origin: %s", allowedOrigin)

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("❌ Server failed: %v", err)
	}
}

func generateRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err == nil {
		return fmt.Sprintf("%x", buf)
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
