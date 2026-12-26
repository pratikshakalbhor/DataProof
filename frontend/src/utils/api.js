// ─────────────────────────────────────────
// api.js — Go Backend API calls with Auth
// Base URL: http://localhost:5000
// ─────────────────────────────────────────
import axios from 'axios';

export const resolveApiBaseUrl = () => {
  const configured = (process.env.REACT_APP_API_URL || '').trim();
  if (configured) {
    if (process.env.NODE_ENV === 'production' && /^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/i.test(configured)) {
      console.error('[api] REACT_APP_API_URL cannot point to localhost in production:', configured);
      return '';
    }
    return configured.replace(/\/api\/?$/, '');
  }
  if (process.env.NODE_ENV === 'production') {
    console.error('[api] REACT_APP_API_URL is missing in production build');
    return '';
  }
  return 'http://localhost:5001';
};

const BASE_URL = resolveApiBaseUrl();
const API_URL = BASE_URL ? `${BASE_URL}/api` : '/api';

const TOKEN_KEY = 'dp_token';
const ADDRESS_KEY = 'dp_address';
const EXPIRES_AT_KEY = 'dp_expiresAt';

// ── Session helpers ──
export const getStoredToken = () => localStorage.getItem(TOKEN_KEY);
export const getStoredAddress = () => localStorage.getItem(ADDRESS_KEY);
export const getStoredExpiresAt = () => localStorage.getItem(EXPIRES_AT_KEY);

export const isSessionValid = () => {
  const token = getStoredToken();
  const expiresAt = getStoredExpiresAt();
  if (!token || !expiresAt) return false;
  return new Date(expiresAt) > new Date();
};

export const clearSession = () => {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(ADDRESS_KEY);
  localStorage.removeItem(EXPIRES_AT_KEY);
};

// ── Authenticated API client ──
const apiClient = axios.create({
  baseURL: API_URL,
  headers: { 'Content-Type': 'application/json' },
});

// Request interceptor: attach Bearer token to every request
apiClient.interceptors.request.use((config) => {
  const token = getStoredToken();
  if (token) {
    config.headers.Authorization = `Bearer ${token}`;
  }
  return config;
}, (error) => Promise.reject(error));

// Response interceptor: handle 401 Unauthorized
apiClient.interceptors.response.use(
  (response) => response,
  (error) => {
    if (error.response && error.response.status === 401) {
      clearSession();
      // Dispatch a custom event so App.jsx can redirect to login
      window.dispatchEvent(new CustomEvent('dp:session-expired'));
    }
    return Promise.reject(error);
  }
);

// ─────────────────────────────────────────
// 1. UPLOAD FILE
// ─────────────────────────────────────────
export const uploadFile = async (file, wallet, expiry, parentId, note, fileHash, extra = {}) => {
  const formData = new FormData();
  formData.append("file", file);
  formData.append("wallet", (wallet || "").toLowerCase());
  if (expiry) formData.append("expiryDate", expiry);
  if (parentId) formData.append("parentFileId", parentId);
  if (note) formData.append("versionNote", note);
  if (fileHash) formData.append("fileHash", fileHash);
  if (extra.registrationMode) formData.append("registrationMode", extra.registrationMode);
  if (extra.registryVersion) formData.append("registryVersion", extra.registryVersion);
  if (extra.certificateId) formData.append("certificateId", extra.certificateId);
  if (extra.recipientAddress) formData.append("recipientAddress", extra.recipientAddress);

  const res = await apiClient.post(`/upload`, formData, {
    headers: { 'Content-Type': 'multipart/form-data' },
  });
  return res.data;
};

// ─────────────────────────────────────────
// 2. VERIFY FILE
// ─────────────────────────────────────────
export const verifyFile = async (file, fileId, wallet) => {
  const formData = new FormData();
  formData.append("file", file);
  if (fileId) formData.append("fileId", fileId);
  if (wallet) formData.append("wallet", wallet.toLowerCase());

  const res = await apiClient.post(`/verify`, formData, {
    headers: { 'Content-Type': 'multipart/form-data' },
  });
  return res.data;
};

export const sealTransaction = async (fileId, txHash, chainId) => {
  const res = await apiClient.post(`/seal`, { fileId, txHash, chainId });
  return res.data;
};

export const confirmTransaction = async (fileId, txHash, extra = {}) => {
  const res = await apiClient.post(`/confirm-tx`, { fileId, txHash, ...extra });
  return res.data;
};

export const updateFileTxStatus = async (fileId, payload) => {
  const res = await apiClient.patch(`/files/${encodeURIComponent(fileId)}/tx`, payload);
  return res.data;
};

export const verifyByHash = async (hash, fileId) => {
  const res = await apiClient.post(`/verify-hash`, { hash, fileId: fileId || undefined });
  return res.data;
};

// ─────────────────────────────────────────
// 3. GET ALL FILES
// ─────────────────────────────────────────
export const getAllFiles = async (walletAddress, isBlockchain = false) => {
  if (!walletAddress) return { files: [], count: 0 };
  const wallet = walletAddress.toLowerCase();
  let query = `?wallet=${wallet}`;
  if (isBlockchain) query += "&blockchain=true";

  const res = await apiClient.get(`/files${query}`);
  return res.data;
};

export const getFileById = async (fileId) => {
  const res = await apiClient.get(`/files/${fileId}`);
  return res.data;
};

export const getFileVersions = async (fileId) => {
  const res = await apiClient.get(`/files/${fileId}/versions`);
  return res.data;
};

// ─────────────────────────────────────────
// 4. ARCHIVE & RESTORE
// ─────────────────────────────────────────
export const archiveFile = async (fileId, wallet) => {
  const res = await apiClient.put(`/files/${fileId}/archive`, { wallet: wallet?.toLowerCase() });
  return res.data;
};

export const getArchivedFiles = async (walletAddress) => {
  const wallet = (walletAddress || "").toLowerCase();
  const query = wallet ? `?wallet=${wallet}` : "";
  const res = await apiClient.get(`/files/archive/all${query}`);
  return res.data;
};

export const restoreFromArchive = async (fileId, wallet) => {
  const res = await apiClient.post(`/files/${fileId}/restore-archive`, { wallet: wallet?.toLowerCase() });
  return res.data;
};

// ─────────────────────────────────────────
// 5. RESTORE FILE (Internal Backend Override Only)
// ─────────────────────────────────────────
export const parseApiError = async (err, fallback = 'Request failed') => {
  const resp = err?.response;
  if (!resp) return err?.message || fallback;
  const data = resp.data;
  if (data instanceof Blob) {
    try {
      const text = await data.text();
      try {
        const json = JSON.parse(text);
        const msg = json?.error || json?.message || text;
        const code = json?.code ? ` [${json.code}]` : '';
        const hint = json?.hint ? ` (${json.hint})` : '';
        return `HTTP ${resp.status}: ${msg}${code}${hint}`;
      } catch {
        return `HTTP ${resp.status}: ${text || fallback}`;
      }
    } catch {
      return `HTTP ${resp.status}: ${fallback}`;
    }
  }
  if (typeof data === 'string') return `HTTP ${resp.status}: ${data}`;
  if (data && typeof data === 'object') {
    const msg = data.error || data.message || fallback;
    const code = data.code ? ` [${data.code}]` : '';
    const hint = data.hint ? ` (${data.hint})` : '';
    return `HTTP ${resp.status}: ${msg}${code}${hint}`;
  }
  return `HTTP ${resp.status}: ${fallback}`;
};

export const restoreFile = async (fileId, filename) => {
  try {
    const res = await apiClient.post(`/restore/${encodeURIComponent(fileId)}`, {}, { responseType: 'blob' });
    // Prefer server-provided filename/checksum when available.
    const cd = res.headers?.['content-disposition'] || res.headers?.get?.('content-disposition') || '';
    let serverName = '';
    const m = /filename="?([^";]+)"?/i.exec(cd);
    if (m && m[1]) serverName = m[1];
    const name = serverName || (filename ? `RESTORED_${filename}` : 'RESTORED_document');
    downloadBlob(res.data, name);
    return { success: true, filename: name, checksum: res.headers?.['x-checksum-sha256'] || '' };
  } catch (err) {
    console.error('Restore error:', err);
    throw new Error(await parseApiError(err, 'Restoration failed'));
  }
};

// ─────────────────────────────────────────
// 6. GET STATS
// ─────────────────────────────────────────

export const reattachOriginalFile = async (fileId, file) => {
  const formData = new FormData();
  formData.append('file', file);
  try {
    const res = await apiClient.post(`/restore/${encodeURIComponent(fileId)}/reattach-original`, formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
    return res.data;
  } catch (err) {
    console.error('Reattach error:', err);
    throw new Error(await parseApiError(err, 'Reattachment failed'));
  }
};

export const getStats = async (walletAddress) => {
  const wallet = (walletAddress || "").toLowerCase();
  const query = wallet ? `?wallet=${wallet}` : "";
  const res = await apiClient.get(`/stats${query}`);
  return res.data;
};

// ─────────────────────────────────────────
// 7. EXTRAS
// ─────────────────────────────────────────
export const downloadOriginalFile = async (fileId, filename) => {
  try {
    const res = await apiClient.get(`/files/${encodeURIComponent(fileId)}/download`, { responseType: 'blob' });
    const cd = res.headers?.['content-disposition'] || '';
    const m = /filename="?([^";]+)"?/i.exec(cd);
    downloadBlob(res.data, (m && m[1]) || filename || 'original_file');
  } catch (err) {
    throw new Error(await parseApiError(err, 'Download failed'));
  }
};

export const downloadModifiedFile = async (fileId, filename) => {
  try {
    const res = await apiClient.get(`/files/${encodeURIComponent(fileId)}/download-modified`, { responseType: 'blob' });
    const cd = res.headers?.['content-disposition'] || '';
    const m = /filename="?([^";]+)"?/i.exec(cd);
    downloadBlob(res.data, (m && m[1]) || filename || 'modified_file');
  } catch (err) {
    throw new Error(await parseApiError(err, 'Download failed'));
  }
};

export const downloadCertificate = async (fileId) => {
  const res = await apiClient.get(`/files/${fileId}/certificate`, { responseType: 'blob' });
  downloadBlob(res.data, `Certificate_${fileId}.pdf`);
};

export const getAuditLogs = async (walletAddress) => {
  const wallet = (walletAddress || "").toLowerCase();
  const query = wallet ? `?wallet=${wallet}` : "";
  const res = await apiClient.get(`/audit-logs${query}`);
  return res.data;
};

export const healthCheck = async () => {
  try {
    const res = await axios.get(`${BASE_URL}/`);
    return res.status === 200;
  } catch {
    return false;
  }
};

// ── Binary Download Helper ──
export const downloadBlob = (blob, filename) => {
  const url = window.URL.createObjectURL(new Blob([blob]));
  const link = document.createElement('a');
  link.href = url;
  link.setAttribute('download', filename);
  document.body.appendChild(link);
  link.click();
  link.parentNode.removeChild(link);
  window.URL.revokeObjectURL(url);
};

// ─────────────────────────────────────────
// Public (unauthenticated) endpoints
// ─────────────────────────────────────────
const publicClient = axios.create({
  baseURL: API_URL,
  headers: { 'Content-Type': 'application/json' },
});

export const requestNonce = async (address, chainId) => {
  const res = await publicClient.post('/auth/nonce', { address, chainId });
  return res.data;
};

export const verifySignature = async (message, signature) => {
  const res = await publicClient.post('/auth/verify', { message, signature });
  return res.data;
};

export const logoutAPI = async (token) => {
  try {
    await publicClient.post('/auth/logout', {}, {
      headers: { Authorization: `Bearer ${token}` },
    });
  } catch {
    // Ignore logout errors
  }
};

export const getPublicVerify = async (fileId) => {
  const res = await publicClient.get(`/public/verify/${fileId}`);
  return res.data;
};

export { apiClient };
export default apiClient;