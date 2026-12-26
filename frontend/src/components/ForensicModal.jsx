/**
 * ForensicModal.jsx — Word-level diff highlighting
 * Handles docx word-level changes (not just line-level)
 */
import React, { useState, useEffect, useCallback, useRef } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import {
  Shield, Microscope, AlertTriangle, RefreshCw,
  FileText, X, Link, ExternalLink,
  FileSearch, Activity, ShieldCheck, ShieldAlert, RotateCcw, Download
} from 'lucide-react';
import '../styles/ForensicModal.css';
import { apiClient, downloadModifiedFile } from '../utils/api';
import { getTxUrl, getNetworkConfig, getContractConfig } from '../utils/blockchain';

// ── Risk Ring ─────────────────────────────────────────────────
function RiskRing({ score, level }) {
  const r    = 36;
  const circ = 2 * Math.PI * r;
  const fill = circ - (score / 100) * circ;
  const colors = {
    SECURE:'#B5F23D', LOW:'#F2B45C', MEDIUM:'#f97316',
    HIGH:'#F06A6A', CRITICAL:'#E05A5A',
  };
  const color = colors[level] || colors.SECURE;
  return (
    <div className="risk-ring-wrap">
      <svg width={90} height={90} viewBox="0 0 90 90">
        <circle cx={45} cy={45} r={r} fill="none"
          stroke="rgba(255,255,255,0.07)" strokeWidth={7}/>
        <circle cx={45} cy={45} r={r} fill="none" stroke={color}
          strokeWidth={7} strokeLinecap="round"
          strokeDasharray={circ} strokeDashoffset={fill}
          transform="rotate(-90 45 45)"
          style={{transition:'stroke-dashoffset 1s ease'}}/>
        <text x={45} y={49} textAnchor="middle" dominantBaseline="middle"
          fill={color} fontSize={16} fontWeight={800}
          fontFamily="monospace">{score}</text>
      </svg>
      <span className="risk-ring-label" style={{color}}>{level}</span>
    </div>
  );
}

// ── Word-level diff algorithm ─────────────────────────────────
function computeWordDiff(oldStr, newStr) {
  const oldWords = oldStr.split(/(\s+)/);
  const newWords = newStr.split(/(\s+)/);

  // LCS-based word diff
  const m = oldWords.length;
  const n = newWords.length;

  // Build LCS table
  const dp = Array.from({length: m + 1}, () => new Array(n + 1).fill(0));
  for (let i = 1; i <= m; i++) {
    for (let j = 1; j <= n; j++) {
      if (oldWords[i-1] === newWords[j-1]) {
        dp[i][j] = dp[i-1][j-1] + 1;
      } else {
        dp[i][j] = Math.max(dp[i-1][j], dp[i][j-1]);
      }
    }
  }

  // Backtrack to get diff
  const result = [];
  let i = m, j = n;
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && oldWords[i-1] === newWords[j-1]) {
      result.unshift({type: 'same', word: oldWords[i-1]});
      i--; j--;
    } else if (j > 0 && (i === 0 || dp[i][j-1] >= dp[i-1][j])) {
      result.unshift({type: 'added', word: newWords[j-1]});
      j--;
    } else {
      result.unshift({type: 'removed', word: oldWords[i-1]});
      i--;
    }
  }
  return result;
}

// ── Render text with word highlights ─────────────────────────
function HighlightedText({ text, otherText, side }) {
  if (!text || !otherText) {
    return <span style={{color: '#9CA39B'}}>{text}</span>;
  }

  // We always want to compare orig vs tamp
  // computeWordDiff(orig, tamp)
  const wordDiff = computeWordDiff(
    side === 'orig' ? text : otherText,
    side === 'orig' ? otherText : text,
  );

  return (
    <>
      {wordDiff.map((item, idx) => {
        // Unchanged text looks the same on both sides
        if (item.type === 'same') {
          return <span key={idx} style={{color:'#D5DDD0'}}>{item.word}</span>;
        }

        // LEFT PANEL (Original): Highlight words that were removed/changed
        if (side === 'orig' && item.type === 'removed') {
          return (
            <span key={idx} style={{
              background: 'rgba(245, 158, 11, 0.2)', // Soft Amber
              color: '#fcd34d', 
              borderRadius: 3,
              padding: '1px 3px',
              fontWeight: 700,
              border: '1px solid rgba(245, 158, 11, 0.3)',
            }}>
              {item.word}
            </span>
          );
        }

        // RIGHT PANEL (Tampered): Highlight words that were added/modified
        if (side === 'tamp' && item.type === 'added') {
          return (
            <span key={idx} style={{
              background: 'rgba(20, 184, 166, 0.2)', // Soft Green
              color: '#6ee7b7', 
              borderRadius: 3,
              padding: '1px 3px',
              fontWeight: 700,
              border: '1px solid rgba(20, 184, 166, 0.3)',
            }}>
              {item.word}
            </span>
          );
        }

        // Hide words that don't belong to the respective side
        if (side === 'orig' && item.type === 'added') return null;
        if (side === 'tamp' && item.type === 'removed') return null;

        return <span key={idx} style={{color:'#D5DDD0'}}>{item.word}</span>;
      })}
    </>
  );
}

// ── Line-by-line diff with word highlighting ─────────────────
function LineDiffWithWordHighlight({ origText, tampText, changes, origName, tampName, origRef, tampRef, onOrigScroll, onTampScroll, currentChange, totalChanges }) {
  const [viewMode, setViewMode] = useState('side'); // side | lines | summary

  const origLines = origText?.split('\n') || [];
  const tampLines = tampText?.split('\n') || [];

  const maxLen = Math.max(origLines.length, tampLines.length);

  // Determine which lines differ
  const diffLines = [];
  for (let i = 0; i < maxLen; i++) {
    const o = origLines[i] ?? '';
    const t = tampLines[i] ?? '';
    if (o !== t) {
      const type = !o ? 'added' : !t ? 'removed' : 'modified';
      diffLines.push({ lineNum: i+1, orig: o, tamp: t, type });
    }
  }

  return (
    <div>
      {/* Summary banner */}
      <div style={{
        background:'rgba(234,179,8,.08)',
        border:'1px solid rgba(234,179,8,.25)',
        borderRadius:10, padding:'12px 16px', marginBottom:14,
      }}>
        <div style={{fontSize:11, fontWeight:800, color:'#F6C57A',
          textTransform:'uppercase', letterSpacing:'.08em', marginBottom:6}}>
          ⚠️ Forensic Analysis Summary
        </div>
        <p style={{color:'#D5DDD0', fontSize:12, lineHeight:1.7, margin:0}}>
          Blockchain integrity check <strong style={{color:'#FF8A8A'}}>failed</strong>.{' '}
          <strong style={{color:'#FF8A8A', background:'rgba(240,106,106,.2)',
            padding:'1px 5px', borderRadius:3}}>Red strikethrough</strong> = removed words,{' '}
          <strong style={{color:'#6ee7b7', background:'rgba(181,242,61,.2)',
            padding:'1px 5px', borderRadius:3}}>Green highlight</strong> = added/changed words.
        </p>
      </div>

      {/* Stats */}
      <div style={{display:'flex', gap:10, marginBottom:12, flexWrap:'wrap', alignItems:'center'}}>
        <span style={{fontSize:11, fontWeight:700, padding:'3px 10px', borderRadius:20,
          background:'rgba(240,106,106,.15)', color:'#FF8A8A',
          border:'1px solid rgba(240,106,106,.3)'}}>
          {diffLines.length} line{diffLines.length!==1?'s':''} changed
        </span>
        <span style={{fontSize:11, fontWeight:700, padding:'3px 10px', borderRadius:20,
          background:'rgba(181,242,61,.1)', color:'#B5F23D',
          border:'1px solid rgba(181,242,61,.3)'}}>
          {origLines.length} → {tampLines.length} lines total
        </span>

        {/* View toggle */}
        <div style={{marginLeft:'auto', display:'flex', gap:4}}>
          {[
            {key:'side',    label:'Side by Side'},
            {key:'lines',   label:`Changed Lines (${diffLines.length})`},
          ].map(t => (
            <button key={t.key} onClick={()=>setViewMode(t.key)} style={{
              padding:'4px 12px', borderRadius:7, border:'none', cursor:'pointer',
              background: viewMode===t.key ? 'rgba(255,255,255,.1)' : 'transparent',
              color: viewMode===t.key ? '#F4F4F0' : '#6F7770',
              fontSize:11, fontWeight:600, fontFamily:'inherit',
            }}>{t.label}</button>
          ))}
        </div>
      </div>

      {/* ── SIDE BY SIDE VIEW ── */}
      {viewMode === 'side' && (
        <div style={{
          border:'1px solid #101010', borderRadius:10, overflow:'hidden',
          display:'flex', flexDirection:'column', height:'60vh',
        }}>
          {/* Headers */}
          <div style={{display:'grid', gridTemplateColumns:'1fr 1fr', flexShrink:0}}>
            <div style={{
              padding:'8px 14px',
              background:'rgba(181,242,61,.08)',
              borderBottom:'1px solid rgba(181,242,61,.2)',
              borderRight:'1px solid #101010',
            }}>
              <div style={{fontSize:10, fontWeight:800, color:'#B5F23D',
                textTransform:'uppercase', letterSpacing:'.08em'}}>
                ✅ Original (Blockchain Sealed)
              </div>
              <div style={{fontSize:9, color:'#5F675F', fontFamily:'monospace', marginTop:2}}>
                {origName}
              </div>
            </div>
            <div style={{
              padding:'8px 14px',
              background:'rgba(240,106,106,.06)',
              borderBottom:'1px solid rgba(240,106,106,.2)',
            }}>
              <div style={{fontSize:10, fontWeight:800, color:'#F06A6A',
                textTransform:'uppercase', letterSpacing:'.08em'}}>
                🔴 Tampered (Modified)
              </div>
              <div style={{fontSize:9, color:'#5F675F', fontFamily:'monospace', marginTop:2}}>
                {tampName}
              </div>
            </div>
          </div>

          {/* Paired rows (single scroll container keeps panels in sync) */}
          <div ref={(el) => { if (origRef) origRef.current = el; if (tampRef) tampRef.current = el; }} onScroll={onOrigScroll}
            style={{flex:1, overflowY:'auto', overflowX:'hidden'}}>
            {Array.from({length: maxLen}, (_, i) => {
              const o = origLines[i] ?? '';
              const t = tampLines[i] ?? '';
              const changed = o !== t;
              const isCurrent = currentChange !== -1 && i === currentChange;

              return (
                <div key={i} style={{
                  display:'grid', gridTemplateColumns:'1fr 1fr',
                  borderBottom:'1px solid #0f1f2e',
                  ...(isCurrent && { outline:'2px solid #B5F23D', outlineOffset:'-2px' }),
                }}>
                  {/* Original cell */}
                  <div style={{
                    padding:'6px 14px 6px 10px',
                    borderRight:'1px solid #101010',
                    background: changed ? 'rgba(240,106,106,.05)' : 'transparent',
                    display:'flex', gap:8, alignItems:'flex-start',
                  }}>
                    <span style={{
                      fontSize:9, color:'#303030', fontFamily:'monospace',
                      minWidth:24, paddingTop:2, flexShrink:0, userSelect:'none',
                    }}>{i+1}</span>
                    <span style={{
                      fontSize:12, fontFamily:'monospace', lineHeight:1.6,
                      overflowWrap:'break-word', wordBreak:'break-word',
                      whiteSpace:'pre-wrap', flex:1,
                    }}>
                      {changed ? (
                        <HighlightedText text={o} otherText={t} side="orig"/>
                      ) : (
                        <span style={{color:'#9CA39B'}}>{o}</span>
                      )}
                    </span>
                  </div>
                  {/* Tampered cell */}
                  <div style={{
                    padding:'6px 14px 6px 10px',
                    background: changed ? 'rgba(181,242,61,.04)' : 'transparent',
                    display:'flex', gap:8, alignItems:'flex-start',
                  }}>
                    <span style={{
                      fontSize:9, color:'#303030', fontFamily:'monospace',
                      minWidth:24, paddingTop:2, flexShrink:0, userSelect:'none',
                    }}>{i+1}</span>
                    <span style={{
                      fontSize:12, fontFamily:'monospace', lineHeight:1.6,
                      overflowWrap:'break-word', wordBreak:'break-word',
                      whiteSpace:'pre-wrap', flex:1,
                    }}>
                      {changed ? (
                        <HighlightedText text={t} otherText={o} side="tamp"/>
                      ) : (
                        <span style={{color:'#9CA39B'}}>{t}</span>
                      )}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* ── CHANGED LINES VIEW ── */}
      {viewMode === 'lines' && (
        <div style={{display:'flex', flexDirection:'column', gap:8, maxHeight:420, overflowY:'auto'}}>
          {diffLines.length === 0 ? (
            <div style={{textAlign:'center', padding:24, color:'#6F7770', fontSize:12}}>
              No line-level differences detected
            </div>
          ) : diffLines.map((dl, i) => (
            <motion.div key={i}
              initial={{opacity:0, x:-8}} animate={{opacity:1, x:0}}
              transition={{delay:i*0.03}}
              style={{
                border:'1px solid rgba(234,179,8,.25)',
                borderLeft:'4px solid #F6C57A',
                borderRadius:8, overflow:'hidden',
                background:'rgba(234,179,8,.04)',
              }}>
              {/* Line number */}
              <div style={{
                display:'flex', alignItems:'center', gap:8,
                padding:'5px 12px',
                borderBottom:'1px solid rgba(234,179,8,.15)',
              }}>
                <span style={{
                  fontSize:9, fontWeight:800, padding:'1px 8px', borderRadius:20,
                  background: dl.type === 'added' ? 'rgba(181,242,61,.15)'
                    : dl.type === 'removed' ? 'rgba(240,106,106,.15)'
                    : 'rgba(234,179,8,.15)',
                  color: dl.type === 'added' ? '#B5F23D'
                    : dl.type === 'removed' ? '#F06A6A'
                    : '#F6C57A',
                  border: `1px solid ${dl.type === 'added' ? 'rgba(181,242,61,.3)'
                    : dl.type === 'removed' ? 'rgba(240,106,106,.3)'
                    : 'rgba(234,179,8,.3)'}`,
                  textTransform:'uppercase',
                }}>{dl.type.toUpperCase()}</span>
                <span style={{fontSize:10, color:'#6F7770', fontFamily:'monospace'}}>
                  Line {dl.lineNum}
                </span>
              </div>

              {/* Original line with removed words struck */}
              {dl.orig !== undefined && (
                <div style={{
                  display:'flex', gap:8, padding:'6px 12px',
                  background:'rgba(240,106,106,.06)',
                  borderBottom:'1px solid rgba(240,106,106,.1)',
                }}>
                  <span style={{
                    color:'#F06A6A', fontWeight:800, fontSize:14,
                    fontFamily:'monospace', flexShrink:0,
                  }}>−</span>
                  <code style={{
                    fontSize:12, fontFamily:'monospace', wordBreak:'break-all',
                    lineHeight:1.6, flex:1,
                  }}>
                    <HighlightedText text={dl.orig} otherText={dl.tamp} side="orig"/>
                  </code>
                </div>
              )}

              {/* Tampered line with added words highlighted */}
              {dl.tamp !== undefined && (
                <div style={{
                  display:'flex', gap:8, padding:'6px 12px',
                  background:'rgba(181,242,61,.05)',
                }}>
                  <span style={{
                    color:'#B5F23D', fontWeight:800, fontSize:14,
                    fontFamily:'monospace', flexShrink:0,
                  }}>+</span>
                  <code style={{
                    fontSize:12, fontFamily:'monospace', wordBreak:'break-all',
                    lineHeight:1.6, flex:1,
                  }}>
                    <HighlightedText text={dl.tamp} otherText={dl.orig} side="tamp"/>
                  </code>
                </div>
              )}
            </motion.div>
          ))}
        </div>
      )}
    </div>
  );
}



// ── Cancellation / error helpers ──────────────────────────────
function isCancelError(e) {
  return e?.code === 'ERR_CANCELED'
    || e?.name === 'Canceled'
    || e?.name === 'AbortError'
    || e?.message === 'canceled'
    || e?.message === 'AbortError';
}

function formatApiError(e) {
  if (e?.response) {
    const body = e.response.data;
    const msg = body?.error || body?.message || (typeof body === 'string' ? body : '');
    return `HTTP ${e.response.status}${msg ? ': ' + msg : ''}`;
  }
  if (e?.code === 'ERR_NETWORK') return 'Network error — backend is unreachable';
  if (e?.code === 'ECONNABORTED') return 'Request timed out';
  return e?.message || 'Unknown error';
}

// ── Main Modal ────────────────────────────────────────────────
export default function ForensicModal({ fileId, filename, onClose, onRestored }) {
  const [data,      setData]      = useState(null);
  const [loading,   setLoading]   = useState(true);
  const [error,     setError]     = useState('');
  const [tab,       setTab]       = useState('diff');
  const [restoring, setRestoring] = useState(false);
  const [restored,  setRestored]  = useState(false);
  const [reattachFile, setReattachFile] = useState(null);
  const [reattaching, setReattaching] = useState(false);
  const [reattachMsg, setReattachMsg] = useState('');
  const [currentChange, setCurrentChange] = useState(0);

  const cancelRef = useRef(null);
  const origScrollRef = useRef(null);
  const tampScrollRef = useRef(null);

  const fetchData = useCallback(async () => {
    if (!fileId) { setError('No file ID'); setLoading(false); return; }
    // Abort any in-flight request before starting a new one (prevents races/Stack)
    if (cancelRef.current) { cancelRef.current.abort(); cancelRef.current = null; }
    const controller = new AbortController();
    cancelRef.current = controller;
    setLoading(true); setError('');
    try {
      const res = await apiClient.get(`/file/forensic-compare/${encodeURIComponent(fileId)}`, { signal: controller.signal });
      const json = res.data;
      console.log('[ForensicModal] API Response:', {
        tamperedAvailable: json.tamperedAvailable,
        origTextLen: json.originalText?.length,
        tampTextLen: json.tamperedText?.length,
        origHash: json.originalHash?.slice(0,16),
        tampHash: json.modifiedHash?.slice(0,16),
        isIdentical: json.isIdentical,
        changesCount: json.changes?.length,
        sameContent: json.originalText === json.tamperedText,
      });
      setData(json);
      // Auto-open comparison view when a modified document is available
      setTab(json.tamperedAvailable ? 'diff' : (json.isBinary && !json.isTextComparable ? 'preview' : 'diff'));
    } catch(e) {
      // Intentionally aborted (unmount / StrictMode remount / new fetch) is not an error
      if (isCancelError(e)) return;
      setError(formatApiError(e));
    } finally {
      if (cancelRef.current === controller) { cancelRef.current = null; setLoading(false); }
    }
  }, [fileId]);

  // ── Synchronized scrolling ─────────────────────────────────
  let isScrolling = false;
  const handleOrigScroll = (e) => {
    if (isScrolling) return;
    isScrolling = true;
    if (tampScrollRef.current) tampScrollRef.current.scrollTop = e.target.scrollTop;
    setTimeout(() => { isScrolling = false; }, 50);
  };
  const handleTampScroll = (e) => {
    if (isScrolling) return;
    isScrolling = true;
    if (origScrollRef.current) origScrollRef.current.scrollTop = e.target.scrollTop;
    setTimeout(() => { isScrolling = false; }, 50);
  };

  // ── Change navigation ──────────────────────────────────────
  const goToNextChange = () => {
    const diffLines = data?.changes || [];
    if (diffLines.length === 0) return;
    setCurrentChange((prev) => (prev + 1) % diffLines.length);
  };
  const goToPrevChange = () => {
    const diffLines = data?.changes || [];
    if (diffLines.length === 0) return;
    setCurrentChange((prev) => (prev - 1 + diffLines.length) % diffLines.length);
  };

  useEffect(() => {
    fetchData();
    return () => {
      if (cancelRef.current) { cancelRef.current.abort(); cancelRef.current = null; }
    };
  }, [fetchData]);

  const parseBlobError = async (e, fallback) => {
    const resp = e?.response;
    if (resp?.data instanceof Blob) {
      try {
        const text = await resp.data.text();
        try {
          const j = JSON.parse(text);
          const code = j?.code ? ` [${j.code}]` : '';
          const hint = j?.hint ? ` (${j.hint})` : '';
          return `HTTP ${resp.status}: ${j?.error || j?.message || text}${code}${hint}`;
        } catch {
          return `HTTP ${resp.status}: ${text || fallback}`;
        }
      } catch { /* ignore */ }
    }
    if (resp?.status) return `HTTP ${resp.status}: ${resp?.data?.error || e?.message || fallback}`;
    return e?.message || fallback;
  };

  const handleRestore = async () => {
    setRestoring(true);
    setError('');
    try {
      const res = await apiClient.post(`/restore/${encodeURIComponent(fileId)}`, {}, { responseType: 'blob' });
      const blob = res.data;
      const cd = res.headers?.['content-disposition'] || '';
      let serverName = '';
      const m = /filename="?([^";]+)"?/i.exec(cd);
      if (m && m[1]) serverName = m[1];
      const name = serverName || `RESTORED_${data?.fileName || filename || 'document'}`;
      const url  = URL.createObjectURL(blob);
      const a    = document.createElement('a');
      a.href     = url;
      a.download = name;
      document.body.appendChild(a); a.click();
      document.body.removeChild(a); URL.revokeObjectURL(url);
      setRestored(true); onRestored?.(); await fetchData();
    } catch(e) {
      setError('Restore failed: ' + await parseBlobError(e, 'Restore request failed'));
    } finally {
      setRestoring(false);
    }
  };

  const handleReattachOriginal = async () => {
    if (!reattachFile) { setReattachMsg('Select the original file to reattach.'); return; }
    setReattaching(true); setReattachMsg('');
    try {
      const { reattachOriginalFile } = await import('../utils/api');
      await reattachOriginalFile(fileId, reattachFile);
      setReattachMsg('Original reattached successfully. You can now download the exact original.');
      setReattachFile(null);
      setRestored(false);
      onRestored?.();
      await fetchData();
    } catch (e) {
      setReattachMsg('Reattach failed: ' + (e.message || 'Unknown error'));
    } finally {
      setReattaching(false);
    }
  };

  const handleDownloadModified = async () => {
    if (!data?.fileId) return;
    try {
      const ext = data.fileName ? '.' + data.fileName.split('.').pop() : '';
      const modifiedName = `${data.fileName || fileId}_modified${ext}`;
      await downloadModifiedFile(data.fileId, modifiedName);
    } catch(e) {
      setError('Download modified failed: ' + e.message);
    }
  };



  // Resolve clean text
  const origText  = data?.originalText || data?.original || '';
  const tampText  = data?.tamperedText  || data?.modified  || '';
  const origClean = origText?.startsWith('data:') ? '' : origText;
  const tampClean = tampText?.startsWith('data:') ? '' : tampText;

  const changes          = data?.changes || data?.diff || [];
  const isCritical        = data?.riskLevel === 'CRITICAL' || data?.riskLevel === 'HIGH';
  const canRestore = (data?.status === 'tampered' || !data?.isIdentical) && !restored;

  const originalUnavailable = !!(
    (typeof error === 'string' && /ORIGINAL_BYTES_UNAVAILABLE|ORIGINAL_DECRYPT_FAILED|ORIGINAL_INTEGRITY_FAILED|Original file not available|original binary unavailable/i.test(error)) ||
    (data?.textOnlyFallback && /original binary unavailable/i.test(data?.tamperedMessage || ''))
  );
  const origName  = data?.fileName || filename || fileId;
  const tampName  = `${origName} (modified)`;

  return (
    <AnimatePresence>
      <motion.div className="forensic-overlay"
        initial={{opacity:0}} animate={{opacity:1}} exit={{opacity:0}}
        onClick={e => e.target===e.currentTarget && onClose()}>

        <motion.div
          className={`forensic-modal ${isCritical?'critical':''}`}
          initial={{opacity:0, scale:0.94, y:30}}
          animate={{opacity:1, scale:1, y:0}}
          exit={{opacity:0, scale:0.96}}
          transition={{duration:0.25}}>

          {/* Header */}
          <div className={`forensic-header ${isCritical?'critical':''}`}>
            {data && !loading && (
              <RiskRing score={data.riskScore} level={data.riskLevel}/>
            )}
            <div className="forensic-title-block">
              <div className="forensic-title">
                <h2>
                  <Microscope size={18} style={{verticalAlign:'middle',marginRight:8}}/>
                  Forensic Audit Report
                </h2>
                {isCritical && !loading && (
                  <motion.span animate={{opacity:[1,.5,1]}}
                    transition={{duration:1.2, repeat:Infinity}}
                    className="badge badge-critical">
                    <ShieldAlert size={11} style={{marginRight:4}}/>TAMPER DETECTED
                  </motion.span>
                )}
                {data && !loading && !isCritical && (
                  <span className="badge badge-valid">
                    <ShieldCheck size={11} style={{marginRight:4}}/>VERIFIED
                  </span>
                )}
                {restored && (
                  <span className="badge badge-restored">
                    <RotateCcw size={11} style={{marginRight:4}}/>RESTORED
                  </span>
                )}
                {data && !loading && (
                  <span className={`badge badge-risk-${(data.riskLevel||'SECURE').toLowerCase()}`}>
                    RISK: {data.riskLevel}
                  </span>
                )}
              </div>
              <div className="forensic-subtitle">
                {origName}
                {data?.txHash && data.txHash !== 'pending' && (
                  <> · TX: {data.txHash.slice(0,16)}...</>
                )}
              </div>
            </div>

            <div className="forensic-tabs">
              {[
                {key:'diff',    label:<><Activity size={13} style={{verticalAlign:'middle',marginRight:4}}/>Diff</>},
                {key:'preview', label:<><FileSearch size={13} style={{verticalAlign:'middle',marginRight:4}}/>Preview</>},
                {key:'info',    label:<><FileText size={13} style={{verticalAlign:'middle',marginRight:4}}/>Info</>},
              ].map(({key, label}) => (
                <button key={key}
                  className={`forensic-tab ${tab===key?'active':''}`}
                  onClick={()=>setTab(key)}>
                  {label}
                </button>
              ))}
              <button
                className="forensic-tab forensic-action"
                onClick={()=>{ setTab('diff'); fetchData(); }}
                disabled={loading}
                title="Re-fetch the forensic comparison">
                <RefreshCw size={13} style={{verticalAlign:'middle',marginRight:4}}/>Retry
              </button>
              <button
                className="forensic-tab forensic-action"
                onClick={onClose}
                title="Close the forensic report">
                <X size={13} style={{verticalAlign:'middle',marginRight:4}}/>Close
              </button>
            </div>

            <button onClick={onClose} className="forensic-close">
              <X size={20}/>
            </button>
          </div>

          {/* Restore success banner */}
          {restored && (
            <motion.div initial={{opacity:0,y:-10}} animate={{opacity:1,y:0}}
              style={{
                padding:'12px 18px', background:'rgba(181,242,61,.08)',
                border:'1px solid rgba(181,242,61,.3)',
                display:'flex', alignItems:'center', gap:10, flexShrink:0,
              }}>
              <ShieldCheck size={18} color="#B5F23D"/>
              <div>
                <div style={{fontSize:13, fontWeight:800, color:'#B5F23D'}}>
                  Original file restored
                </div>
                <div style={{fontSize:11, color:'#9CA39B', marginTop:2}}>
                  RESTORED_{origName} downloaded to your computer
                </div>
              </div>
            </motion.div>
          )}

          {/* Body */}
          <div className="forensic-body">

            {loading && (
              <div className="forensic-loading">
                <div className="forensic-spinner"/>
                Generating forensic comparison...
              </div>
            )}

            {!loading && error && (
              <div className="forensic-error">
                <div className="forensic-error-icon">
                  <AlertTriangle size={32}/>
                </div>
                <div className="forensic-error-message">{error}</div>
                <button className="forensic-retry-btn" onClick={fetchData}>
                  <RefreshCw size={14} style={{marginRight:6}}/>Retry
                </button>
                <div className="forensic-error-hint">
                  <strong>Possible causes:</strong>
                  <ul>
                    <li>You are not the owner of this document (access denied)</li>
                    <li>The document no longer exists (removed or trashed)</li>
                    <li>The original file is missing from storage (vault/IPFS/backup)</li>
                    <li>Backend server not running or API base URL misconfigured</li>
                  </ul>
                </div>
              </div>
            )}

            {!loading && !error && data && (
              <>
                {/* DIFF TAB */}
                {tab === 'diff' && (
                  <div className="forensic-diff-wrap">
                    {data.textOnlyFallback && (
                      <div style={{
                        padding:'10px 14px', marginBottom:12, borderRadius:10,
                        background:'rgba(242,180,92,.10)', border:'1px solid rgba(242,180,92,.35)',
                        color:'#fcd34d', fontSize:12, fontWeight:700
                      }}>
                        Text-only comparison fallback (stored extracted texts). Original/tampered binary file was unavailable, so this view uses persisted text evidence.
                      </div>
                    )}
                    {data.tamperedAvailable && changes && changes.length > 0 && (
                      <div style={{
                        display:'flex', alignItems:'center', gap:10,
                        padding:'10px 16px', marginBottom:10,
                        background:'rgba(181,242,61,.08)',
                        border:'1px solid rgba(181,242,61,.2)',
                        borderRadius:10,
                      }}>
                        <button onClick={goToPrevChange} disabled={currentChange === 0} style={{
                          padding:'6px 14px', borderRadius:8, border:'1px solid rgba(255,255,255,.15)',
                          background:'rgba(255,255,255,.06)', color:'#F4F4F0', cursor:'pointer',
                          fontSize:12, fontWeight:700,
                        }}>◀ Previous Change</button>
                        <span style={{fontSize:11, color:'#6F7770', fontFamily:'monospace'}}>
                          Change {currentChange + 1} of {changes.length}
                        </span>
                        <button onClick={goToNextChange} disabled={currentChange >= changes.length - 1} style={{
                          padding:'6px 14px', borderRadius:8, border:'1px solid rgba(255,255,255,.15)',
                          background:'rgba(255,255,255,.06)', color:'#F4F4F0', cursor:'pointer',
                          fontSize:12, fontWeight:700,
                        }}>Next Change ▶</button>
                      </div>
                    )}
                    {!data.tamperedAvailable ? (
                      <div style={{textAlign:'center', padding:40}}>
                        <div style={{
                          width:56, height:56, borderRadius:'50%',
                          background:'rgba(242,180,92,.12)',
                          display:'flex', alignItems:'center', justifyContent:'center',
                          margin:'0 auto 16px',
                        }}>
                          <FileSearch size={28} color="#F2B45C"/>
                        </div>
                        <h3 style={{color:'#F2B45C', fontSize:15, fontWeight:700, marginBottom:8}}>
                          No modified document available for comparison.
                        </h3>
                        <p style={{color:'#9CA39B', fontSize:12, lineHeight:1.7,
                          maxWidth:420, margin:'0 auto'}}>
                          {data.tamperedMessage ||
                            'The original document is secured and verified. Upload a modified copy on the Verify page to generate a diff.'}
                        </p>
                      </div>
                    ) : origClean && tampClean ? (
                      <LineDiffWithWordHighlight
                        origText={origClean}
                        tampText={tampClean}
                        changes={changes}
                        origName={origName}
                        tampName={tampName}
                        origRef={origScrollRef}
                        tampRef={tampScrollRef}
                        onOrigScroll={handleOrigScroll}
                        onTampScroll={handleTampScroll}
                        currentChange={currentChange}
                        totalChanges={changes?.length || 0}
                      />
                    ) : (
                      <div style={{textAlign:'center', padding:40, color:'#6F7770', fontSize:12}}>
                        📄 Text extraction unavailable. Use Preview tab.
                      </div>
                    )}
                  </div>
                )}

                {/* PREVIEW TAB */}
                {tab === 'preview' && (
                  <div className="forensic-preview-wrap">
                    <div className="forensic-preview-pane original">
                      <div className="forensic-preview-label">
                        <span className="forensic-preview-dot"/>
                        <span className="forensic-preview-label-text">ORIGINAL SECURED FILE</span>
                        <span style={{marginLeft:'auto', fontSize:9, fontWeight:800,
                          background:'rgba(181,242,61,.15)', color:'#B5F23D',
                          padding:'2px 8px', borderRadius:4}}>
                          ✅ BLOCKCHAIN SEALED
                        </span>
                      </div>
                      <div className="forensic-preview-content">
                        {origClean
                          ? <pre>{origClean}</pre>
                          : <div className="binary-evidence-card">
                              <Shield size={24} color="#B5F23D" style={{marginBottom:10}}/>
                              <div style={{fontSize:12, color:'#9CA39B'}}>
                                Text unavailable — use Diff tab
                              </div>
                            </div>
                        }
                      </div>
                    </div>

                    <div style={{width:1, background:'rgba(240,106,106,.2)',
                      margin:'0 4px', flexShrink:0}}/>

                    <div className="forensic-preview-pane modified">
                      <div className="forensic-preview-label">
                        <span className="forensic-preview-dot"/>
                        <span className="forensic-preview-label-text">TAMPERED FILE</span>
                        {!data.tamperedAvailable
                          ? <span style={{marginLeft:'auto', fontSize:9, fontWeight:800,
                              color:'#F2B45C'}}>NOT YET AVAILABLE</span>
                          : <span style={{marginLeft:'auto', fontSize:9, fontWeight:800,
                              background:'rgba(240,106,106,.15)', color:'#F06A6A',
                              padding:'2px 8px', borderRadius:4}}>
                              🔴 MODIFIED
                            </span>
                        }
                      </div>
                      <div className="forensic-preview-content">
                        {!data.tamperedAvailable
                          ? <div style={{display:'flex', alignItems:'center',
                              justifyContent:'center', minHeight:200,
                              color:'#6F7770', flexDirection:'column', gap:8}}>
                              <AlertTriangle size={24} color="#F2B45C"/>
                              <div style={{fontSize:12, textAlign:'center', lineHeight:1.6}}>
                                No tampered version yet.<br/>
                                Use <strong style={{color:'#F4F4F0'}}>Verify</strong> with modified file.
                              </div>
                            </div>
                          : tampClean
                            ? <pre>{tampClean}</pre>
                            : <div className="binary-evidence-card">
                                <Shield size={24} color="#F06A6A" style={{marginBottom:10}}/>
                                <div style={{fontSize:12, color:'#9CA39B'}}>
                                  Text unavailable — use Diff tab
                                </div>
                              </div>
                        }
                      </div>
                    </div>
                  </div>
                )}

                {/* INFO TAB */}
                {tab === 'info' && (
                  <div className="forensic-info-wrap">
                    <div className="forensic-info-title">
                      <FileText size={16} style={{verticalAlign:'middle', marginRight:8}}/>
                      File Intelligence Report
                    </div>
                    {[
                      {label:'File ID',         val: data.fileId},
                      {label:'Filename',        val: data.fileName},
                      {label:'MIME Type',       val: data.mimeType},
                      {label:'File Size',       val: data.fileSize
                        ? `${(data.fileSize/1024).toFixed(1)} KB` : '--'},
                      {label:'Status',          val: data.status?.toUpperCase()},
                      {label:'Risk Score',      val: `${data.riskScore}/100 — ${data.riskLevel}`},
                      {label:'Integrity',       val: data.isIdentical
                        ? '✅ Identical' : '❌ Tampered'},
                      {label:'Original Hash',   val: data.originalHash},
                      {label:'Modified Hash',   val: data.modifiedHash},
                      {label:'TX Hash',         val: data.txHash},
                      {label:'Block Number',    val: data.blockNumber ? `#${data.blockNumber}` : '--'},
                      {label:'Contract',        val: data.contractAddress || getContractConfig().cryptoVaultAddress || '--'},
                      {label:'Network',         val: data.network || getNetworkConfig().name},
                      {label:'Wallet',          val: data.walletAddress},
                      {label:'Uploaded',        val: data.uploadedAt
                        ? new Date(data.uploadedAt).toLocaleString() : '--'},
                    ].map(({label, val}) => (
                      <div key={label} className="forensic-info-row">
                        <span className="forensic-info-label">{label}</span>
                        <span className="forensic-info-value">{val||'--'}</span>
                      </div>
                    ))}
                    {getTxUrl(data.txHash) && (
                      <a href={getTxUrl(data.txHash)}
                        target="_blank" rel="noreferrer"
                        className="forensic-etherscan-link">
                        <Link size={13} style={{marginRight:6}}/>
                        View Blockchain Proof on Explorer
                        <ExternalLink size={11} style={{marginLeft:4}}/>
                      </a>
                    )}
                  </div>
                )}
              </>
            )}
          </div>

          {/* Footer */}
          {!loading && !error && data && (
            <div className="forensic-footer">
              <div className="forensic-footer-left">
                <span className="forensic-footer-filename">
                  {data.fileName || filename}
                </span>
                <span className={`badge badge-${data.status||'pending'}`}>
                  {data.status?.toUpperCase()}
                </span>
              </div>
              <div className="forensic-footer-actions">

                {data.txHash && data.txHash!=='pending' && data.txHash.startsWith('0x') && (
                  <motion.a whileHover={{scale:1.03}} whileTap={{scale:0.97}}
                    href={`https://sepolia.etherscan.io/tx/${data.txHash}`}
                    target="_blank" rel="noreferrer" className="btn-blockchain">
                    <Link size={14} style={{marginRight:6}}/>Blockchain Proof
                  </motion.a>
                )}
                {originalUnavailable && (
                  <div style={{display:'flex',alignItems:'center',gap:8,flexWrap:'wrap'}}>
                    <input
                      type="file"
                      accept=".docx,.pdf,.txt,.md,.png,.jpg,.jpeg"
                      onChange={(e)=>{ setReattachFile(e.target.files?.[0] || null); setReattachMsg(''); }}
                      style={{maxWidth:220,color:'#D5DDD0',fontSize:12}}
                    />
                    <motion.button whileHover={{scale:1.03}} whileTap={{scale:0.97}}
                      disabled={reattaching || !reattachFile} onClick={handleReattachOriginal} className="btn-restore">
                      {reattaching ? 'Reattaching?' : 'Reattach Original'}
                    </motion.button>
                  </div>
                )}
                {reattachMsg && <span style={{fontSize:12,color:reattachMsg.startsWith('Reattach failed')||reattachMsg.startsWith('Select') ? '#FF8A8A' : '#34d399',maxWidth:420}}>{reattachMsg}</span>}
                {canRestore && (
                  <motion.button whileHover={{scale:1.03}} whileTap={{scale:0.97}}
                    disabled={restoring} onClick={handleRestore} className="btn-restore">
                    {restoring
                      ? <><RefreshCw size={14} style={{marginRight:6,
                          animation:'spin 1s linear infinite'}}/>Restoring...</>
                      : <><RotateCcw size={14} style={{marginRight:6}}/>Restore Original</>
                    }
                  </motion.button>
                )}
                {data.tamperedAvailable && (
                  <motion.button whileHover={{scale:1.03}} whileTap={{scale:0.97}}
                    onClick={handleDownloadModified} className="btn-restore">
                    <Download size={14} style={{marginRight:6}}/>Download Modified
                  </motion.button>
                )}
                <button onClick={onClose} className="btn-close-modal">Close</button>
              </div>
            </div>
          )}

        </motion.div>
      </motion.div>
    </AnimatePresence>
  );
}
