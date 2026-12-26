import React, { useState, useRef } from 'react';
import { ShieldCheck, ShieldAlert, UploadCloud, Loader2, Lock } from 'lucide-react';
import { sha256File } from '../utils/merkle';

import { verifyByHash } from '../utils/api';
import { resolveVerificationLabel, VERIFICATION_STATE } from '../utils/blockchain';
import BlockchainProofCard from '../components/BlockchainProofCard';

export default function PrivateVerify({ walletAddress, onNotify }) {
  const [file, setFile] = useState(null);
  const [fileId, setFileId] = useState('');
  const [hashing, setHashing] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [result, setResult] = useState(null);
  const [error, setError] = useState('');
  const fileRef = useRef();

  const run = async () => {
    if (!file) { setError('Select a document first'); return; }
    setHashing(true); setError(''); setResult(null);
    try {
      const hash = await sha256File(file);
      setHashing(false);
      setVerifying(true);
      const data = await verifyByHash('0x' + hash, fileId || undefined);
      setResult(data);
      const st = data.chainState || data.status || VERIFICATION_STATE.NOT_REGISTERED;
      onNotify?.(resolveVerificationLabel(st, data.registrationMode, data.isIssuerCert), data.isMatch ? 'success' : 'error');
    } catch (e) {
      setError(e.response?.data?.error || e.message || 'Verification failed');
    } finally {
      setHashing(false);
      setVerifying(false);
    }
  };

  return (
    <div className="page">
      <h1 style={{ fontSize: 28, fontWeight: 800, marginBottom: 8 }}>Private Verification</h1>
      <p style={{ color: '#94a3b8', marginBottom: 24, fontSize: 13 }}>
        Hash your document locally in the browser. Only the SHA-256 fingerprint is sent —
        the raw file never leaves your device.
      </p>

      <div style={{ display: 'flex', alignItems: 'center', gap: 10, padding: '10px 14px', background: 'rgba(20,184,166,.08)', border: '1px solid rgba(20,184,166,.2)', borderRadius: 10, marginBottom: 20, fontSize: 12, color: '#14b8a6' }}>
        <Lock size={14} /> Privacy mode: only the hash is transmitted. No file bytes, filename, or text.
      </div>

      {error && (
        <div style={{ padding: 12, background: 'rgba(239,68,68,.08)', color: '#f87171', border: '1px solid rgba(239,68,68,.3)', borderRadius: 10, marginBottom: 16, fontSize: 13 }}>
          {error}
        </div>
      )}

      <div className="card glass-card" style={{ padding: 24, marginBottom: 20, cursor: 'pointer', border: '1.5px dashed var(--border-light)' }}
        onClick={() => fileRef.current?.click()}>
        <input ref={fileRef} type="file" style={{ display: 'none' }} onChange={e => e.target.files[0] && setFile(e.target.files[0])} />
        <div style={{ textAlign: 'center' }}>
          <UploadCloud size={28} color="#38bdf8" style={{ marginBottom: 8 }} />
          <h3 style={{ fontSize: 15, fontWeight: 700, marginBottom: 4 }}>{file ? file.name : 'Select document to verify'}</h3>
          <p style={{ fontSize: 12, color: '#64748b' }}>PDF, DOCX, TXT, images, and more</p>
        </div>
      </div>

      <div style={{ marginBottom: 20 }}>
        <label style={{ fontSize: 11, color: '#94a3b8', display: 'block', marginBottom: 6 }}>Optional File ID reference</label>
        <input value={fileId} onChange={e => setFileId(e.target.value)} placeholder="FILE-1234567890"
          style={{ width: '100%', padding: '10px 12px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,.2)', color: '#e2e8f0', fontSize: 12, fontFamily: 'monospace' }} />
      </div>

      <button onClick={run} disabled={!file || hashing || verifying}
        style={{ padding: '12px 24px', borderRadius: 10, background: 'linear-gradient(135deg,#00d4ff,#0088cc)', color: '#000', fontWeight: 800, fontSize: 13, border: 'none', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8 }}>
        {(hashing || verifying) && <Loader2 size={16} style={{ animation: 'spin 1s linear infinite' }} />}
        {hashing ? 'Hashing locally...' : verifying ? 'Verifying...' : 'Verify Privately'}
      </button>

      {result && (
        <div style={{ marginTop: 24, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ padding: 20, background: result.isMatch ? 'rgba(20,184,166,.06)' : 'rgba(239,68,68,.06)', border: `1px solid ${result.isMatch ? 'rgba(20,184,166,.3)' : 'rgba(239,68,68,.3)'}`, borderRadius: 12 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 8 }}>
              {result.isMatch ? <ShieldCheck size={24} color="#14b8a6" /> : <ShieldAlert size={24} color="#ef4444" />}
              <span style={{ fontSize: 16, fontWeight: 800, color: result.isMatch ? '#14b8a6' : '#ef4444' }}>
                {resolveVerificationLabel(result.chainState || result.status, result.registrationMode, result.isIssuerCert)}
              </span>
            </div>
            <div style={{ fontSize: 12, color: '#cbd5e1' }}>{result.message}</div>
          </div>

          <BlockchainProofCard
            state={result.chainState || result.status || VERIFICATION_STATE.NOT_REGISTERED}
            registrationMode={result.registrationMode}
            isIssuerCert={Boolean(result.isIssuerCert)}
            originalHash={result.currentHash}
            blockchainHash={result.blockchainHash || (result.isMatch ? result.originalHash : '—')}
            txHash={result.txHash}
            blockNumber={result.blockNumber}
            timestamp={result.chainTimestamp}
            uploaderWallet={result.chainOwner}
            contractAddress={result.contractAddress}
            network={result.network}
            title="Private Blockchain Proof"
          />
        </div>
      )}
    </div>
  );
}
