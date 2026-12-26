import React, { useState, useRef } from 'react';
import { motion } from 'framer-motion';
import { UploadCloud, ShieldCheck, Loader2, FileText } from 'lucide-react';
import { sha256File, buildMerkleTree, computeLeaf } from '../utils/merkle';
import { registerBatchOnChain, getContractConfig, getNetworkConfig } from '../utils/blockchain';
import { isAddress } from 'ethers';
import { apiClient } from '../utils/api';

const randomBatchId = () => {
  const arr = new Uint8Array(32);
  crypto.getRandomValues(arr);
  return '0x' + Array.from(arr).map(b => b.toString(16).padStart(2, '0')).join('');
};

export default function BatchRegistration({ walletAddress, onNotify }) {
  const [files, setFiles] = useState([]);
  const [hashing, setHashing] = useState(false);
  const [progress, setProgress] = useState(0);
  const [root, setRoot] = useState(null);
  const [proofs, setProofs] = useState(null);
  const [batchId] = useState(randomBatchId());
  const [registering, setRegistering] = useState(false);
  const [result, setResult] = useState(null);
  const [error, setError] = useState('');
  const fileRef = useRef();

  const handleFiles = async (fileList) => {
    const arr = Array.from(fileList || []);
    if (arr.length === 0) return;
    setHashing(true);
    setError('');
    setRoot(null);
    setProofs(null);
    setResult(null);
    try {
      if (!walletAddress || !isAddress(walletAddress)) {
        throw new Error('Connect a valid wallet before building a batch. The issuer address is required for Merkle proofs.');
      }
      const { merkleBatchRegistryAddress } = getContractConfig();
      if (!merkleBatchRegistryAddress || !isAddress(merkleBatchRegistryAddress)) {
        throw new Error('Merkle batch registry address is missing or invalid. Check REACT_APP_MERKLE_BATCH_REGISTRY_ADDRESS.');
      }
      const { chainIdDecimal } = getNetworkConfig();
      if (!Number.isInteger(chainIdDecimal) || chainIdDecimal <= 0) {
        throw new Error('Chain ID is missing or invalid.');
      }
      const issuer = walletAddress;
      const items = [];
      for (let i = 0; i < arr.length; i++) {
        const f = arr[i];
        const hash = await sha256File(f);
        items.push({ file: f, hash, certId: `CERT-${i + 1}`, issuer });
        setProgress(Math.round(((i + 1) / arr.length) * 100));
      }
      const leaves = items.map(it =>
        computeLeaf(it.hash, it.certId, it.issuer, batchId, chainIdDecimal, merkleBatchRegistryAddress)
      );
      const { root: r, proofs: p } = buildMerkleTree(leaves);
      setRoot(r);
      setProofs({ items, proofs: p });
      setFiles(items);
    } catch (e) {
      setError(e.message || 'Hashing failed');
    } finally {
      setHashing(false);
    }
  };

  const register = async () => {
    if (!proofs) return;
    setRegistering(true);
    setError('');
    try {
      if (!walletAddress || !isAddress(walletAddress)) {
        throw new Error('Connect a valid wallet before registering the batch.');
      }
      const { items, proofs: p } = proofs;
      const normalizeHash = (h) => {
        const hex = String(h || '').trim().toLowerCase();
        const clean = hex.startsWith('0x') ? hex.slice(2) : hex;
        if (!/^[0-9a-f]{64}$/.test(clean)) throw new Error('Invalid SHA-256 hash (expected 32-byte hex)');
        return '0x' + clean;
      };
      const docHashes = items.map(it => normalizeHash(it.hash));
      const certIds = items.map(it => it.certId);
      const issuers = items.map(it => {
        const issuer = it?.issuer;
        if (!issuer || !isAddress(issuer)) throw new Error('Missing or invalid issuer address for batch item.');
        if (issuer.toLowerCase() !== walletAddress.toLowerCase()) throw new Error('Issuer address does not match connected wallet.');
        return issuer;
      });

      // 1) Prepare DB record first (idempotent) so confirmation has a record to update.
      await apiClient.post('/batches/prepare', {
        batchId,
        rootHash: root,
        documents: items.map((it, i) => ({
          docHash: normalizeHash(it.hash),
          certId: it.certId,
          issuer: it.issuer,
          merkleProof: p[i],
        })),
      });

      // 2) Register on-chain (dynamic gas estimation handled inside).
      const tx = await registerBatchOnChain(batchId, root, docHashes, certIds, issuers);

      // 3) Confirm backend (idempotent; backend can also reconcile missing records).
      await apiClient.post('/batches/confirm-tx', { batchId, txHash: tx.txHash });

      setResult({ ...tx, batchId });
      onNotify?.('Batch registered on-chain', 'success');
    } catch (e) {
      setError(e.message || 'Registration failed');
    } finally {
      setRegistering(false);
    }
  };

  return (
    <div className="page">
      <h1 style={{ fontSize: 28, fontWeight: 800, marginBottom: 8 }}>Batch Registration</h1>
      <p style={{ color: '#94a3b8', marginBottom: 24, fontSize: 13 }}>
        Register multiple documents in a single Merkle batch on-chain. Hashes are computed locally.
      </p>

      {error && (
        <div style={{ padding: 12, background: 'rgba(239,68,68,.08)', color: '#f87171', border: '1px solid rgba(239,68,68,.3)', borderRadius: 10, marginBottom: 16, fontSize: 13 }}>
          {error}
        </div>
      )}

      <div
        className="card glass-card"
        style={{ padding: 24, marginBottom: 20, border: '1px dashed rgba(255,255,255,.15)', cursor: 'pointer' }}
        onDragOver={e => { e.preventDefault(); }}
        onDrop={e => { e.preventDefault(); handleFiles(e.dataTransfer.files); }}
        onClick={() => fileRef.current?.click()}
      >
        <input ref={fileRef} type="file" multiple style={{ display: 'none' }} onChange={e => e.target.files && handleFiles(e.target.files)} />
        <div style={{ textAlign: 'center' }}>
          <UploadCloud size={32} color="#38bdf8" style={{ marginBottom: 10 }} />
          <h3 style={{ fontSize: 16, fontWeight: 700, marginBottom: 4 }}>Drop multiple documents</h3>
          <p style={{ fontSize: 12, color: '#64748b' }}>SHA-256 computed locally in your browser</p>
        </div>
      </div>

      {hashing && (
        <div style={{ marginBottom: 20 }}>
          <Loader2 size={16} style={{ animation: 'spin 1s linear infinite', verticalAlign: 'middle', marginRight: 8 }} />
          <span style={{ fontSize: 12, color: '#94a3b8' }}>Hashing... {progress}%</span>
        </div>
      )}

      {Array.isArray(files) && files.length > 0 && !hashing && proofs && (
        <div className="card glass-card" style={{ padding: 20, marginBottom: 20 }}>
          <div style={{ fontSize: 11, fontWeight: 800, color: '#e2e8f0', textTransform: 'uppercase', letterSpacing: '.08em', marginBottom: 12 }}>
            Batch Preview — {files.length} documents
          </div>
          <div style={{ fontSize: 11, fontFamily: 'monospace', color: '#38bdf8', wordBreak: 'break-all', marginBottom: 12 }}>
            Root: {root}
          </div>
          <div style={{ fontSize: 10, fontFamily: 'monospace', color: '#64748b', marginBottom: 12 }}>
            Batch ID: {batchId}
          </div>
          <ul style={{ listStyle: 'none', padding: 0, margin: 0, fontSize: 12 }}>
            {files.map((f, i) => {
              const hash = typeof f?.hash === 'string' ? f.hash : '';
              const name = f?.file?.name || (hash ? hash.slice(0, 12) + '...' : 'Unknown file');
              const shortHash = hash ? ('0x' + hash.slice(0, 12) + '...') : 'N/A';
              return (
                <li key={i} style={{ padding: '4px 0', borderBottom: '1px solid rgba(255,255,255,.05)', display: 'flex', alignItems: 'center', gap: 8 }}>
                  <FileText size={12} color="#94a3b8" />
                  <span style={{ color: '#cbd5e1' }}>{name}</span>
                  <span style={{ marginLeft: 'auto', color: '#64748b', fontFamily: 'monospace', fontSize: 10 }}>{shortHash}</span>
                </li>
              );
            })}
          </ul>
        </div>
      )}

      {root && (
        <motion.button
          whileHover={{ scale: 1.02 }} whileTap={{ scale: 0.98 }}
          onClick={register}
          disabled={registering}
          style={{ padding: '12px 24px', borderRadius: 10, background: 'linear-gradient(135deg,#00d4ff,#0088cc)', color: '#000', fontWeight: 800, fontSize: 13, border: 'none', cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8 }}
        >
          {registering ? <Loader2 size={16} style={{ animation: 'spin 1s linear infinite' }} /> : <ShieldCheck size={16} />}
          {registering ? 'Registering on-chain...' : 'Register Batch on Blockchain'}
        </motion.button>
      )}

      {result && (
        <div style={{ marginTop: 20, padding: 16, background: result.confirmed ? 'rgba(20,184,166,.08)' : 'rgba(245,158,11,.08)', border: result.confirmed ? '1px solid rgba(20,184,166,.3)' : '1px solid rgba(245,158,11,.3)', borderRadius: 10 }}>
          <div style={{ color: result.confirmed ? '#14b8a6' : '#f59e0b', fontWeight: 800, marginBottom: 8 }}>{result.confirmed ? 'Batch Registered' : 'On-Chain Tx Recorded (Backend confirmation pending)'}</div>
          <div style={{ fontSize: 11, fontFamily: 'monospace', color: '#94a3b8' }}>Batch ID: {result.batchId}</div>
          <div style={{ fontSize: 11, fontFamily: 'monospace', color: '#94a3b8' }}>TX: {result.txHash}</div>
          {!result.confirmed && (
            <button className="btn btn-secondary" style={{ marginTop: 10 }} onClick={async () => {
              setError('');
              try {
                await apiClient.post('/batches/confirm-tx', { batchId: result.batchId, txHash: result.txHash });
                setResult({ ...result, confirmed: true });
                onNotify?.('Batch confirmed in backend', 'success');
              } catch (e) {
                setError(e.response?.data?.error || e.message || 'Backend confirmation failed');
              }
            }}>Retry Backend Confirmation</button>
          )}
        </div>
      )}
    </div>
  );
}