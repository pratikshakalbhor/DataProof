package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

// PinataResponse is the JSON body returned by Pinata's pinning API.
type PinataResponse struct {
	IpfsHash  string `json:"IpfsHash"`
	PinSize   int    `json:"PinSize"`
	Timestamp string `json:"Timestamp"`
}

// UploadToPinata uploads fileData to Pinata/IPFS and returns:
//   - Full gateway URL  (e.g. https://gateway.pinata.cloud/ipfs/<CID>)
//   - The raw CID string
//   - Any error
//
// No mock fallback: if PINATA_JWT is missing or the upload fails the error
// is propagated so the caller can respond with a proper 500/503.
func UploadToPinata(fileData []byte, filename string) (string, string, error) {
	jwt := os.Getenv("PINATA_JWT")
	if jwt == "" {
		return "", "", fmt.Errorf("PINATA_JWT environment variable is not set - cannot upload to IPFS")
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", "", fmt.Errorf("pinata: create form file: %w", err)
	}
	if _, err = io.Copy(part, bytes.NewReader(fileData)); err != nil {
		return "", "", fmt.Errorf("pinata: write file part: %w", err)
	}

	metadata := fmt.Sprintf(`{"name":"%s","keyvalues":{"app":"DataProof"}}`, filename)
	_ = writer.WriteField("pinataMetadata", metadata)
	_ = writer.WriteField("pinataOptions", `{"cidVersion":1}`)
	writer.Close()

	apiURL := os.Getenv("PINATA_API_URL")
	if apiURL == "" {
		apiURL = "https://api.pinata.cloud/pinning/pinFileToIPFS"
	}
	req, err := http.NewRequest("POST", apiURL, body)
	if err != nil {
		return "", "", fmt.Errorf("pinata: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("pinata: HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return "", "", fmt.Errorf("pinata: upload rejected (status %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var pinataResp PinataResponse
	if err := json.NewDecoder(resp.Body).Decode(&pinataResp); err != nil {
		return "", "", fmt.Errorf("pinata: parse response: %w", err)
	}
	if pinataResp.IpfsHash == "" {
		return "", "", fmt.Errorf("pinata: empty CID in response")
	}

	gateway := os.Getenv("PINATA_GATEWAY")
	if gateway == "" {
		gateway = "https://gateway.pinata.cloud"
	}
	fullURL := getGatewayURL(gateway, pinataResp.IpfsHash)
	return fullURL, pinataResp.IpfsHash, nil
}

func getGatewayURL(gateway, cid string) string {
	gateway = strings.TrimRight(gateway, "/")
	if strings.HasSuffix(gateway, "/ipfs") {
		return fmt.Sprintf("%s/%s", gateway, cid)
	}
	return fmt.Sprintf("%s/ipfs/%s", gateway, cid)
}

func isLikelyValidCID(cid string) bool {
	if cid == "" || strings.HasPrefix(cid, "local-only") {
		return false
	}
	if len(cid) < 10 || len(cid) > 200 {
		return false
	}
	for _, r := range cid {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		switch r {
		case '-', '_':
			continue
		default:
			return false
		}
	}
	return true
}

func defaultIPFSGateways() []string {
	configGateway := os.Getenv("PINATA_GATEWAY")
	if configGateway == "" {
		configGateway = "https://gateway.pinata.cloud"
	}
	candidates := []string{configGateway}
	fallbacks := []string{
		"https://ipfs.io",
		"https://gateway.pinata.cloud",
		"https://cloudflare-ipfs.com",
		"https://dweb.link",
	}
	for _, fb := range fallbacks {
		if strings.TrimRight(fb, "/") != strings.TrimRight(configGateway, "/") {
			candidates = append(candidates, fb)
		}
	}
	// In tests/local controlled mode, allow disabling public fallbacks.
	if os.Getenv("IPFS_DISABLE_FALLBACKS") == "true" {
		return []string{configGateway}
	}
	return candidates
}

// FetchFromIPFS fetches encrypted file bytes for a given CID, decrypts them with AES,
// and returns the original plaintext bytes.
func FetchFromIPFS(cid string) ([]byte, error) {
	return FetchFromIPFSWithGateways(cid, defaultIPFSGateways())
}

// FetchFromIPFSWithGateways is like FetchFromIPFS but allows callers/tests to control gateways.
func FetchFromIPFSWithGateways(cid string, gateways []string) ([]byte, error) {
	cid = strings.TrimSpace(cid)
	if cid == "" || strings.HasPrefix(cid, "local-only") {
		return nil, fmt.Errorf("IPFS: invalid or local-only CID: %q", cid)
	}
	if !isLikelyValidCID(cid) {
		return nil, fmt.Errorf("IPFS: invalid CID format: %q", cid)
	}
	if len(gateways) == 0 {
		return nil, fmt.Errorf("IPFS: no gateways configured")
	}

	clientTimeout := 20 * time.Second
	if t := strings.TrimSpace(os.Getenv("IPFS_FETCH_TIMEOUT_SECONDS")); t != "" {
		// keep it simple; ignore parse errors and use default
		if d, err := time.ParseDuration(t + "s"); err == nil && d > 0 {
			clientTimeout = d
		}
	}

	var lastErr error
	for _, gw := range gateways {
		gw = strings.TrimSpace(gw)
		if gw == "" {
			continue
		}
		gwURL := getGatewayURL(gw, cid)
		fmt.Printf("[IPFS] Fetching CID %s from gateway: %s\n", cid, gw)

		client := &http.Client{Timeout: clientTimeout}
		resp, err := client.Get(gwURL)
		if err != nil {
			lastErr = fmt.Errorf("gateway %s request failed: %w", gw, err)
			fmt.Printf("[IPFS] request failed for %s: %v\n", gw, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			lastErr = fmt.Errorf("gateway %s returned status %d: %s", gw, resp.StatusCode, strings.TrimSpace(string(body)))
			fmt.Printf("[IPFS] status %d from %s\n", resp.StatusCode, gw)
			continue
		}

		encryptedData, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("gateway %s read error: %w", gw, err)
			continue
		}
		if len(encryptedData) == 0 {
			lastErr = fmt.Errorf("gateway %s returned empty body", gw)
			continue
		}

		decrypted, err := DecryptAES(encryptedData)
		if err != nil {
			return nil, fmt.Errorf("IPFS: data downloaded from %s but AES decryption failed: %w", gw, err)
		}

		fmt.Printf("[IPFS] Successfully fetched and decrypted from %s\n", gw)
		return decrypted, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no gateway attempts were made")
	}
	return nil, fmt.Errorf("IPFS: all gateways failed to fetch CID %s: %w", cid, lastErr)
}
