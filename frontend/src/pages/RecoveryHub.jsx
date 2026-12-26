import { useState, useEffect, useCallback, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { motion, AnimatePresence } from 'framer-motion';
import { 
  CheckCircle2 as CheckCircle, AlertTriangle, Clock, Lock, 
  Search, RefreshCw, Microscope, ChevronDown, 
  ExternalLink, Link, Upload
} from 'lucide-react';
import ForensicModal from '../components/ForensicModal';
import { apiClient } from '../utils/api';

const cardV = {
  initial: { opacity: 0, y: 20 },
  animate: { opacity: 1, y: 0 },
};

const STATUS_CONFIG = {
  valid:    { color: '#B5F23D', bg: 'rgba(181,242,61,0.1)',
              border: 'rgba(181,242,61,0.3)', label: 'VALID',    icon: <CheckCircle size={20} /> },
  tampered: { color: '#F06A6A', bg: 'rgba(240,106,106,0.1)',
              border: 'rgba(240,106,106,0.3)',  label: 'TAMPERED', icon: <AlertTriangle size={20} /> },
  pending:  { color: '#F2B45C', bg: 'rgba(242,180,92,0.1)',
              border: 'rgba(242,180,92,0.3)', label: 'PENDING',  icon: <Clock size={20} /> },
  revoked:  { color: '#6F7770', bg: 'rgba(100,116,139,0.1)',
              border: 'rgba(100,116,139,0.3)',label: 'REVOKED',  icon: <Lock size={20} /> },
};

export default function RecoveryHub({ walletAddress, onNotify }) {
  const navigate = useNavigate();
  const [files,      setFiles]      = useState([]);
  const [loading,    setLoading]    = useState(true);
  const [recovering, setRecovering] = useState('');
  const [filter,     setFilter]     = useState('tampered');
  const [search,     setSearch]     = useState('');
  const [selected,   setSelected]   = useState(null);
  const [forensicFile, setForensicFile] = useState(null);
  const [unavailableById, setUnavailableById] = useState({});
  const [reattachingId, setReattachingId] = useState('');
  const [reattachTargetId, setReattachTargetId] = useState('');
const [uploadFileId, setUploadFileId] = useState(null);
  const [uploading,  setUploading]  = useState(false);

  /* ── Fetch files ── */
  const requestIdRef = useRef(0);
  const hasLoadedRef = useRef(false);

  // Axios signals cancellations with code ERR_CANCELED / name Canceled (or AbortError).
  // Those are intentional (unmount / StrictMode remount / supersede) and must not be logged.
  const isCancellation = (e) =>
    e?.code === 'ERR_CANCELED'
    || e?.name === 'Canceled'
    || e?.name === 'AbortError'
    || e?.message === 'canceled'
    || e?.message === 'AbortError';

  const fetchFiles = useCallback(async (signal = null) => {
    if (!walletAddress) {
      setFiles([]);
      setLoading(false);
      return;
    }

    const rid = ++requestIdRef.current;
    if (!hasLoadedRef.current) setLoading(true);

    try {
      const res = await apiClient.get(`/files?wallet=${walletAddress}`, { signal });
      if (rid !== requestIdRef.current) return; // superseded by a newer request
      if (res.status >= 400) throw new Error(`HTTP Error: ${res.status}`);

      const data = res.data;
      const normalizedFiles = (data.files || []).map(f => ({
        ...f,
        status: f.status || 'pending'
      }));

      setFiles(normalizedFiles);
      hasLoadedRef.current = true;
    } catch (e) {
      if (isCancellation(e)) return; // intentional cancellation — not an error
      if (rid !== requestIdRef.current) return;
      console.error('RecoveryHub Fetch Error:', e.message);
    } finally {
      if (rid === requestIdRef.current) {
        hasLoadedRef.current = true;
        setLoading(false);
      }
    }
  }, [walletAddress]);

  useEffect(() => {
    const controller = new AbortController();
    fetchFiles(controller.signal);
    return () => controller.abort();
  }, [fetchFiles]);

  /* ── Download / Restore ── */
  const handleRestore = async (file) => {
    setRecovering(file.fileId);
    try {
      const { restoreFile } = await import('../utils/api');
      await restoreFile(file.fileId, file.fileName || file.filename);
      onNotify?.('File integrity restored! Original downloaded.', 'success');
      setUnavailableById(prev => { const n={...prev}; delete n[file.fileId]; return n; });
      fetchFiles();
    } catch (e) {
      const msg = e?.message || 'Restore failed';
      onNotify?.('Restore failed: ' + msg, 'error');
      if (/ORIGINAL_BYTES_UNAVAILABLE|ORIGINAL_DECRYPT_FAILED|ORIGINAL_INTEGRITY_FAILED|Original file not available|original binary unavailable/i.test(msg)) {
        setUnavailableById(prev => ({ ...prev, [file.fileId]: true }));
      }
    } finally {
      setRecovering('');
    }
  };

  const handleReattachOriginal = async (file, selectedFile) => {
    if (!selectedFile) return;
    setReattachingId(file.fileId);
    try {
      const { reattachOriginalFile } = await import('../utils/api');
      await reattachOriginalFile(file.fileId, selectedFile);
      onNotify?.('Original reattached successfully. You can now download the exact original.', 'success');
      setUnavailableById(prev => { const n={...prev}; delete n[file.fileId]; return n; });
      fetchFiles();
    } catch (e) {
      onNotify?.('Reattach failed: ' + (e?.message || 'Unknown error'), 'error');
    } finally {
      setReattachingId('');
      const input = document.getElementById('reattach-original-input');
      if (input) input.value = '';
    }
  };

  /* ── Upload Modified File for Comparison ── */
  const handleUploadModified = async (file, selectedFile) => {
    if (!selectedFile) return;
    setUploadFileId(file.fileId);
    setUploading(true);
    try {
      const formData = new FormData();
      formData.append('file', selectedFile);
      await apiClient.post(`/file/forensic-compare/${encodeURIComponent(file.fileId)}`, formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      });
      setUploadFileId(null);
      onNotify?.('Modified file uploaded — forensic comparison generated.', 'success');
      fetchFiles();
    } catch (e) {
      onNotify?.('❌ Upload failed: ' + e.message, 'error');
    } finally {
      setUploading(false);
    }
  };

  /* ── Filtered list ── */
  const filtered = files.filter(f => {
    const fStatus = f.status || 'pending';
    const matchStatus = filter === 'all' || fStatus === filter;
    const matchSearch = !search ||
      f.fileName?.toLowerCase().includes(search.toLowerCase()) ||
      f.filename?.toLowerCase().includes(search.toLowerCase()) ||
      f.fileId?.toLowerCase().includes(search.toLowerCase());
    return matchStatus && matchSearch;
  });

  const tamperedCount = files.filter(f => (f.status || 'pending') === 'tampered').length;

  /* ── Styles ── */
  const S = {
    card:  { background: 'var(--bg-card)',
              border: '1px solid var(--border)',
              borderRadius: 14, padding: '20px 22px', marginBottom: 16 },
    title: { fontSize: 22, fontWeight: 800,
              color: 'var(--text, #F4F4F0)', marginBottom: 4 },
    sub:   { fontSize: 13, color: 'var(--muted, #6F7770)', marginBottom: 24 },
    tab:   (active) => ({
      padding: '6px 16px', borderRadius: 20, fontSize: 12, fontWeight: 700,
      border: 'none', cursor: 'pointer', fontFamily: 'inherit',
      background: active
        ? 'rgba(181,242,61,0.2)' : 'transparent',
      color: active ? '#B5F23D' : 'var(--muted, #6F7770)',
      transition: 'all 0.2s',
    }),
    input: {
      background: 'var(--surface, #0C0C0C)',
      border: '1px solid var(--border, #343B34)',
      borderRadius: 8, padding: '8px 14px', fontSize: 13,
      color: 'var(--text, #F4F4F0)', fontFamily: 'inherit',
      width: '100%', outline: 'none',
    },
    fileRow: (status) => {
      const cfg = STATUS_CONFIG[status] || STATUS_CONFIG.pending;
      return {
        display: 'flex', alignItems: 'center', gap: 14,
        padding: '14px 16px', borderRadius: 10, marginBottom: 10,
        background: cfg.bg, border: `1px solid ${cfg.border}`,
        cursor: 'pointer', transition: 'transform 0.15s',
      };
    },
    btnRestore: {
      background: 'rgba(181,242,61,0.15)',
      border: '1px solid rgba(181,242,61,0.4)',
      color: '#B5F23D', borderRadius: 8, padding: '6px 16px',
      fontSize: 12, fontWeight: 700, cursor: 'pointer',
      fontFamily: 'inherit', whiteSpace: 'nowrap',
      transition: 'all 0.2s',
    },
    mono: { fontFamily: 'var(--font-mono, monospace)', fontSize: 11 },
  };

  return (
    <div className="page-inner">
      {/* Header */}
      <div style={S.title}><RefreshCw size={24} style={{ verticalAlign: 'middle', marginRight: 10 }} className="icon-spin-hover" /> Recovery Hub</div>
      <div style={S.sub}>
        Detect, audit, and restore tampered or compromised files
      </div>

      {/* ── Stats Row ── */}
      <div style={{ display: 'flex', gap: 12, marginBottom: 20,
        flexWrap: 'wrap' }}>
        {[
          { label: 'Total Files',   value: files.length,
            color: '#B5F23D' },
          { label: 'Tampered',      value: tamperedCount,
            color: '#F06A6A' },
          { label: 'Valid',
            value: files.filter(f => f.status === 'valid').length,
            color: '#B5F23D' },
          { label: 'Pending',
            value: files.filter(f => f.status === 'pending').length,
            color: '#F2B45C' },
        ].map(({ label, value, color }) => (
          <motion.div key={label}
            variants={cardV} initial="initial" animate="animate"
            style={{ ...S.card, flex: '1 1 120px',
              minWidth: 110, marginBottom: 0, textAlign: 'center' }}>
            <div style={{ fontSize: 28, fontWeight: 900, color }}>
              {loading ? '--' : value}
            </div>
            <div style={{ fontSize: 11,
              color: 'var(--muted, #6F7770)', marginTop: 2 }}>
              {label}
            </div>
          </motion.div>
        ))}
      </div>

      {/* ── Filter + Search ── */}
      <motion.div style={{ ...S.card, marginBottom: 16 }}
        variants={cardV} initial="initial" animate="animate">
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap',
          marginBottom: 14 }}>
          {['all', 'tampered', 'valid', 'pending', 'revoked'].map(f => (
            <button key={f} style={S.tab(filter === f)}
              onClick={() => setFilter(f)}>
              {f === 'tampered' && tamperedCount > 0
                ? <><AlertTriangle size={14} style={{ marginRight: 6 }} /> Tampered ({tamperedCount})</>
                : f.charAt(0).toUpperCase() + f.slice(1)}
            </button>
          ))}
        </div>
          <div style={{ position: 'relative', flex: 1 }}>
            <Search size={14} style={{ position: 'absolute', left: 12, top: '50%', transform: 'translateY(-50%)', color: 'var(--text-muted)' }} />
            <input
              style={{ ...S.input, paddingLeft: 36 }}
              placeholder="Search by filename or file ID..."
              value={search}
              onChange={e => setSearch(e.target.value)}
            />
          </div>
      </motion.div>

      {/* ── File List ── */}
      <AnimatePresence mode="wait">
        {loading ? (
          <motion.div key="loading"
            initial={{ opacity: 0 }} animate={{ opacity: 1 }}
            style={{ textAlign: 'center', padding: 40,
              color: 'var(--muted)' }}>
            Loading files...
          </motion.div>
        ) : filtered.length === 0 ? (
          <motion.div key="empty"
            initial={{ opacity: 0 }} animate={{ opacity: 1 }}
            style={{ ...S.card, textAlign: 'center',
              padding: 40, color: 'var(--muted)' }}>
            {filter === 'tampered'
              ? 'No tampered files found!'
              : 'No files match your filter.'}
          </motion.div>
        ) : (
          <motion.div key="list"
            initial={{ opacity: 0 }} animate={{ opacity: 1 }}>
            {filtered.map((file, i) => {
              const cfg = STATUS_CONFIG[file.status]
                       || STATUS_CONFIG.pending;
              const isSelected = selected === file.fileId;
              return (
                <motion.div key={file.fileId}
                  initial={{ opacity: 0, y: 16 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={{ delay: i * 0.04 }}
                  whileHover={{ scale: 1.005 }}>

                  {/* ── File Row ── */}
                  <div style={S.fileRow(file.status)}
                    onClick={() =>
                      setSelected(isSelected ? null : file.fileId)}>
                    {/* Icon */}
                    <span style={{ fontSize: 22, flexShrink: 0 }}>
                      {cfg.icon}
                    </span>

                    {/* Info */}
                    <div style={{ flex: 1, minWidth: 0, cursor: 'pointer' }} onClick={(e) => {
                      e.stopPropagation();
                      navigate(`/files/${file.fileId}`);
                    }}>
                      <div style={{ fontSize: 13, fontWeight: 700,
                        overflow: 'hidden', textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap' }}>
                        {file.fileName || file.filename || file.fileId || 'Unknown file'}
                      </div>
                      <div style={{ ...S.mono,
                        color: 'var(--muted)', marginTop: 2 }}>
                        {file.fileId} ·{' '}
                        {file.uploadedAt
                          ? new Date(file.uploadedAt)
                              .toLocaleDateString()
                          : '--'}
                      </div>
                    </div>

                    {/* Status badge */}
                    <span style={{
                      background: cfg.bg, color: cfg.color,
                      border: `1px solid ${cfg.border}`,
                      borderRadius: 20, padding: '2px 10px',
                      fontSize: 10, fontWeight: 800,
                      flexShrink: 0,
                    }}>
                      {cfg.label}
                    </span>

                    {/* Restore button — tampered/corrupted only */}
                      <div style={{ display: 'flex', gap: 6 }}>
                        <button
                          style={{
                            ...S.btnRestore,
                            background: 'rgba(181,242,61,0.1)',
                            border: '1px solid rgba(181,242,61,0.4)',
                            color: '#B5F23D',
                          }}
                          onClick={e => {
                            e.stopPropagation();
                            setForensicFile(file);
                          }}>
                          <Microscope size={14} /> Forensic
                        </button>
                        {(file.status === 'tampered' || file.status === 'corrupted' || file.status === 'under_investigation') && (
                          <button
                            style={S.btnRestore}
                            disabled={recovering === file.fileId}
                            onClick={e => {
                              e.stopPropagation();
                              handleRestore(file);
                            }}>
                            {recovering === file.fileId
                              ? <Clock size={14} className="spin" style={{ marginRight: 6 }} />
                              : <RefreshCw size={14} style={{ marginRight: 6 }} />}
                            {recovering === file.fileId
                              ? 'Restoring...'
                              : 'Restore'}
                          </button>
                        )}
                        {unavailableById[file.fileId] && (
                          <button
                            style={{
                              ...S.btnRestore,
                              background: 'rgba(240,106,106,0.12)',
                              border: '1px solid rgba(240,106,106,0.4)',
                              color: '#FF8A8A',
                            }}
                            disabled={reattachingId === file.fileId}
                            onClick={e => {
                              e.stopPropagation();
                              setReattachTargetId(file.fileId);
                              const input = document.getElementById('reattach-original-input');
                              if (input) input.click();
                            }}>
                            <Upload size={14} style={{ marginRight: 4 }} />
                            {reattachingId === file.fileId ? 'Reattaching...' : 'Reattach Original'}
                          </button>
                        )}
                        {!file.tamperedAvailable && !file.tampered_path && (
                          <button
                            style={{
                              ...S.btnRestore,
                              background: 'rgba(242,180,92,0.15)',
                              border: '1px solid rgba(242,180,92,0.4)',
                              color: '#F2B45C',
                            }}
                            disabled={uploading && uploadFileId === file.fileId}
                            onClick={e => {
                              e.stopPropagation();
                              setUploadFileId(file.fileId);
                              const input = document.getElementById('modified-file-input');
                              if (input) input.click();
                            }}>
                            <Microscope size={14} style={{ marginRight: 4 }} />
                            Upload Modified
                          </button>
                        )}
                        <input
                          id="modified-file-input"
                          type="file"
                          style={{ display: 'none' }}
                          onChange={e => {
                            const f = e.target.files?.[0];
                            if (f) {
                              const targetFile = files.find(fl => fl.fileId === uploadFileId);
                              if (targetFile) handleUploadModified(targetFile, f);
                            }
                          }}
                        />
                        <input
                          id="reattach-original-input"
                          type="file"
                          style={{ display: 'none' }}
                          onChange={e => {
                            const f = e.target.files?.[0];
                            if (f) {
                              const targetFile = files.find(fl => fl.fileId === reattachTargetId);
                              if (targetFile) handleReattachOriginal(targetFile, f);
                            }
                          }}
                        />
                      </div>

                    {/* Expand arrow */}
                    <span style={{
                      color: 'var(--muted)', display: 'flex',
                      flexShrink: 0,
                      transform: isSelected
                        ? 'rotate(180deg)' : 'rotate(0deg)',
                      transition: 'transform 0.2s',
                    }}><ChevronDown size={14} /></span>
                  </div>

                  {/* ── Expanded Detail ── */}
                  <AnimatePresence>
                    {isSelected && (
                      <motion.div
                        initial={{ height: 0, opacity: 0 }}
                        animate={{ height: 'auto', opacity: 1 }}
                        exit={{ height: 0, opacity: 0 }}
                        style={{ overflow: 'hidden' }}>
                        <div style={{
                          ...S.card, marginTop: -6,
                          marginBottom: 10,
                          borderTopLeftRadius: 0,
                          borderTopRightRadius: 0,
                        }}>
                          {[
                            { label: 'File Hash',
                              val: file.originalHash },
                            { label: 'TX Hash',
                              val: file.txHash },
                            { label: 'File Size',
                              val: file.fileSize
                                ? `${(file.fileSize/1024).toFixed(1)} KB`
                                : '--' },
                            { label: 'Wallet',
                              val: file.walletAddress },
                          ].map(({ label, val }) => (
                            <div key={label} style={{
                              display: 'flex', gap: 12,
                              padding: '8px 0',
                              borderBottom:
                                '1px solid var(--border, #343B34)',
                            }}>
                              <span style={{
                                fontSize: 11, width: 80,
                                flexShrink: 0,
                                color: 'var(--muted)',
                              }}>{label}</span>
                              <span style={{
                                ...S.mono, wordBreak: 'break-all',
                                color: 'var(--text)',
                              }}>
                                {val
                                  ? (val.startsWith('0x')
                                    ? `${val.slice(0,16)}...`
                                    : val)
                                  : '--'}
                              </span>
                            </div>
                          ))}

                          {/* TX link */}
                          {file.txHash &&
                           file.txHash !== 'pending' &&
                           file.txHash.startsWith('0x') && (
                            <div style={{ marginTop: 12 }}>
                              <a
                                href={`https://sepolia.etherscan.io/tx/${file.txHash}`}
                                target="_blank" rel="noreferrer"
                                style={{
                                  fontSize: 12, color: '#B5F23D',
                                  textDecoration: 'none',
                                }}>
                                <Link size={12} style={{ marginRight: 6 }} /> View on Etherscan <ExternalLink size={10} style={{ marginLeft: 4 }} />
                              </a>
                            </div>
                          )}
                        </div>
                      </motion.div>
                    )}
                  </AnimatePresence>
                </motion.div>
              );
            })}
          </motion.div>
        )}
      </AnimatePresence>

      {/* Modal: */}
      {forensicFile && (
        <ForensicModal
          fileId={forensicFile.fileId}
          filename={forensicFile.fileName || forensicFile.filename}
          onClose={() => setForensicFile(null)}
          onRestored={() => fetchFiles()}
        />
      )}
    </div>
  );
}
