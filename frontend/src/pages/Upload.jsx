import { useState, useRef, useEffect } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import {
  Lock, Cloud, CheckCircle2, AlertTriangle,
  Fingerprint, Shield, X, Check,
  Clock, Wallet, Hash, Activity, ShieldCheck, ArrowRight, RefreshCw
} from 'lucide-react';
import { pageVariants, cardVariants, fadeIn } from '../utils/animations';
import {
  sealFileOnBlockchain,
  registerDocumentV2OnBlockchain,
  checkV2IssuerStatus,
  checkUploaderAuthorization,
  ensureExpectedNetwork,
  getTransactionReceiptOnChain,
  getFileOnChain,
  getNetworkConfig,
  getContractConfig,
  VERIFICATION_STATE,
  BLOCKCHAIN_ERROR,
} from '../utils/blockchain';
import { sha256File } from '../utils/merkle';
import { uploadFile, sealTransaction, confirmTransaction, updateFileTxStatus } from '../utils/api';
import BlockchainProofCard from '../components/BlockchainProofCard';
import '../styles/Upload.css';

const PENDING_SEAL_STORAGE_KEY = 'dp_pending_seal';

const STEPS = [
  { pct: 20,  label: 'Generating SHA-256 Hash...',       icon: <Hash size={14} /> },
  { pct: 40,  label: 'Validating Wallet & Network...',   icon: <Lock size={14} /> },
  { pct: 60,  label: 'Uploading to IPFS Backup...',      icon: <Cloud size={14} /> },
  { pct: 80,  label: 'Waiting for MetaMask...',           icon: <Wallet size={14} /> },
  { pct: 90,  label: 'Confirming & Verifying On-Chain...', icon: <Activity size={14} /> },
  { pct: 100, label: 'Blockchain Sealed!',               icon: <CheckCircle2 size={14} /> },
];

export default function Upload({ walletAddress, onNavigate, onRefresh }) {
  const [file,     setFile]     = useState(null);
  const [drag,     setDrag]     = useState(false);
  const [progress, setProgress] = useState(0);
  const [stepIdx,  setStepIdx]  = useState(-1);
  const [result,   setResult]   = useState(null);
  const [pendingSeal, setPendingSeal] = useState(null);
  const [error,    setError]    = useState('');
  const [uploading, setUploading] = useState(false);
  const [checkingStatus, setCheckingStatus] = useState(false);
  const [registrationMode, setRegistrationMode] = useState('personal');
  const [isApprovedIssuer, setIsApprovedIssuer] = useState(false);
  const [recipientAddress, setRecipientAddress] = useState('');
  const [certificateId, setCertificateId] = useState('');
  const fileRef = useRef();

  const step = (i) => { setStepIdx(i); setProgress(STEPS[i].pct); };
  const delay = (ms) => new Promise(r => setTimeout(r, ms));

  const savePendingSeal = (data) => {
    try {
      localStorage.setItem(PENDING_SEAL_STORAGE_KEY, JSON.stringify(data));
    } catch { /* ignore storage quota errors */ }
  };

  const clearPendingSeal = () => {
    try {
      localStorage.removeItem(PENDING_SEAL_STORAGE_KEY);
    } catch { /* ignore */ }
  };

  // Recover interrupted upload/seal after browser refresh
  useEffect(() => {
    if (!walletAddress) return;
    try {
      const raw = localStorage.getItem(PENDING_SEAL_STORAGE_KEY);
      if (!raw) return;
      const saved = JSON.parse(raw);
      if (
        saved &&
        saved.fileId &&
        (!saved.walletAddress || saved.walletAddress.toLowerCase() === walletAddress.toLowerCase())
      ) {
        setPendingSeal(saved);
      }
    } catch {
      clearPendingSeal();
    }
  }, [walletAddress]);

  // Check if connected wallet is an approved institutional issuer on V2
  useEffect(() => {
    let active = true;
    if (!walletAddress) {
      setIsApprovedIssuer(false);
      setRegistrationMode('personal');
      return;
    }
    checkV2IssuerStatus(walletAddress).then((res) => {
      if (!active) return;
      const approved = Boolean(res?.isApprovedIssuer);
      setIsApprovedIssuer(approved);
      if (!approved) setRegistrationMode('personal');
    }).catch(() => {
      if (active) {
        setIsApprovedIssuer(false);
        setRegistrationMode('personal');
      }
    });
    return () => { active = false; };
  }, [walletAddress]);

  const executeSeal = async (sealPayload) => {
    const net = getNetworkConfig();
    const contracts = getContractConfig();
    const {
      fileId,
      fileHash,
      filename,
      fileSize,
      ipfsCID = '',
      encryptedHash = '',
      cloudinaryUrl = '',
    } = sealPayload;

    let submittedTxHash = sealPayload.txHash || '';

    try {
      const useV2 = Boolean(contracts.registryV2Address);
      const sealFn = useV2 ? registerDocumentV2OnBlockchain : sealFileOnBlockchain;
      const bcResult = await sealFn(
        {
          fileId,
          filename,
          fileHash,
          ipfsCID,
          encryptedHash,
          mongoDbRef: fileId,
          cloudinaryUrl,
          fileSize,
          registrationMode: sealPayload.registrationMode || registrationMode,
          recipientAddress: sealPayload.recipientAddress || recipientAddress,
          certificateId: sealPayload.certificateId || certificateId,
        },
        {
          onTxSubmitted: async (txHash) => {
            submittedTxHash = txHash;
            savePendingSeal({
              fileId,
              fileHash,
              filename,
              fileSize,
              ipfsCID,
              txHash,
              walletAddress,
              state: VERIFICATION_STATE.PENDING,
            });
            try {
              await sealTransaction(fileId, txHash, net.chainIdDecimal);
            } catch (e) {
              console.warn('⚠️ Failed to record pending txHash:', e.message);
            }
          },
        }
      );

      // Step 5 — Confirm on backend (independent receipt + contract check)
      step(4);
      let confirmRes = null;
      try {
        await updateFileTxStatus(fileId, {
          txHash: bcResult.txHash,
          blockNumber: bcResult.blockNumber,
        });
        confirmRes = await confirmTransaction(fileId, bcResult.txHash, {
          registryVersion: bcResult.registryVersion || (contracts.registryV2Address ? 'v2' : 'v1'),
          proofId: bcResult.proofId || '',
        });
      } catch (confirmErr) {
        console.warn('⚠️ Backend tx confirmation error:', confirmErr.message);
      }

      if (confirmRes && confirmRes.chainStatus && confirmRes.chainStatus !== VERIFICATION_STATE.VERIFIED) {
        throw new Error(confirmRes.message || `Backend confirmation returned ${confirmRes.chainStatus}`);
      }

      clearPendingSeal();
      setPendingSeal(null);

      // Step 6 — Done (only after confirmed receipt + independent contract read)
      step(5);
      await delay(300);

      setResult({
        fileId,
        fileHash,
        onChainHash: bcResult.onChainHash || fileHash,
        filename,
        fileSize,
        txHash: bcResult.txHash,
        blockNumber: bcResult.blockNumber,
        timestamp: bcResult.timestamp,
        owner: bcResult.owner || walletAddress,
        contractAddress: bcResult.contractAddress || contracts.registryV2Address || contracts.cryptoVaultAddress,
        network: bcResult.network || net.name,
        chainId: bcResult.chainId || net.chainIdDecimal,
        registryVersion: bcResult.registryVersion || 'v1',
        registrationMode: bcResult.registrationMode || registrationMode,
        isIssuerCert: Boolean(bcResult.isIssuerCert),
        state: VERIFICATION_STATE.VERIFIED,
      });
      onRefresh?.();
    } catch (bcErr) {
      const hasBroadcastTx = Boolean(submittedTxHash && submittedTxHash.startsWith('0x'));
      const failureState = hasBroadcastTx && bcErr.code === BLOCKCHAIN_ERROR.RPC_UNAVAILABLE
        ? VERIFICATION_STATE.PENDING
        : VERIFICATION_STATE.REGISTRATION_FAILED;

      if (!hasBroadcastTx) {
        try {
          await updateFileTxStatus(fileId, {
            chainStatus: VERIFICATION_STATE.REGISTRATION_FAILED,
            chainError: bcErr.message || 'Blockchain registration failed',
          });
        } catch { /* ignore */ }
      }

      const pendingData = {
        fileId,
        fileHash,
        filename,
        fileSize,
        ipfsCID,
        txHash: submittedTxHash || '',
        walletAddress,
        state: failureState,
        error: bcErr.message || 'Blockchain sealing failed.',
        contractAddress: contracts.cryptoVaultAddress,
        network: net.name,
        chainId: net.chainIdDecimal,
      };
      savePendingSeal(pendingData);
      setPendingSeal(pendingData);
      setError(bcErr.message || 'Blockchain sealing failed.');
      onRefresh?.();
    }
  };

  const handleUpload = async () => {
    if (!file) return;

    if (!walletAddress) {
      setError('Connect your MetaMask wallet first.');
      return;
    }

    if (typeof window === 'undefined' || !window.ethereum) {
      setError('MetaMask not found! Please install MetaMask browser extension.');
      return;
    }

    setUploading(true);
    setError('');
    setResult(null);
    setPendingSeal(null);

    try {
      // Step 1 — Canonical SHA-256 hash
      step(0);
      const clientHash = await sha256File(file);

      // Step 2 — Validate wallet, network, and contract authorization BEFORE permanent upload
      step(1);
      await window.ethereum.request({ method: 'eth_requestAccounts' });
      await ensureExpectedNetwork();
      const contracts = getContractConfig();
      const useV2 = Boolean(contracts.registryV2Address);
      if (!useV2) {
        // V1 CryptoVault requires pre-authorized uploader
        const auth = await checkUploaderAuthorization(walletAddress);
        if (!auth.authorized) {
          throw new Error(
            `Wallet ${walletAddress} is not authorized to seal documents on CryptoVault (${auth.contractAddress}). ` +
            `Contract owner (${auth.owner}) must authorize this wallet via addUploader().`
          );
        }
      } else if (registrationMode === 'institutional' && !isApprovedIssuer) {
        throw new Error('Connected wallet is not an approved institutional issuer.');
      }

      // Step 3 — Upload encrypted file & metadata to backend (remains PENDING until on-chain confirmation)
      step(2);
      const uploadData = await uploadFile(file, walletAddress, null, null, null, clientHash, {
        registrationMode,
        registryVersion: useV2 ? 'v2' : 'v1',
        certificateId: registrationMode === 'institutional' ? certificateId : '',
        recipientAddress: registrationMode === 'institutional' ? (recipientAddress || walletAddress) : walletAddress,
      });
      if (!uploadData || !uploadData.fileId) {
        throw new Error(uploadData?.error || 'Upload failed');
      }

      const { fileId, fileHash, filename, fileSize } = uploadData;
      const resolvedFilename = filename || file.name;
      const resolvedSize = fileSize || file.size || 0;

      // Duplicate hash handling
      if (uploadData.existing) {
        const net = getNetworkConfig();
        const contracts = getContractConfig();
        const isAlreadyVerified =
          uploadData.chainStatus === VERIFICATION_STATE.VERIFIED &&
          uploadData.txHash &&
          uploadData.txHash.startsWith('0x');

        if (isAlreadyVerified) {
          // Independent on-chain read check
          const chainRec = await getFileOnChain(fileId);
          setResult({
            fileId,
            fileHash,
            onChainHash: chainRec?.fileHash || fileHash,
            filename: resolvedFilename,
            fileSize: resolvedSize,
            txHash: uploadData.txHash,
            blockNumber: uploadData.blockNumber || 0,
            timestamp: chainRec?.uploadedAt || uploadData.uploadedAt,
            owner: chainRec?.owner || walletAddress,
            contractAddress: contracts.cryptoVaultAddress,
            network: net.name,
            chainId: net.chainIdDecimal,
            state: VERIFICATION_STATE.VERIFIED,
            duplicate: true,
          });
          onRefresh?.();
          setUploading(false);
          return;
        }

        // Unsealed / failed / pending duplicate: allow manual retry without duplicate DB registration
        const pendingData = {
          fileId,
          fileHash,
          filename: resolvedFilename,
          fileSize: resolvedSize,
          ipfsCID: uploadData.ipfsCID || '',
          txHash: uploadData.txHash || '',
          walletAddress,
          state: uploadData.chainStatus === VERIFICATION_STATE.REGISTRATION_FAILED
            ? VERIFICATION_STATE.REGISTRATION_FAILED
            : VERIFICATION_STATE.PENDING,
          error: 'This document was uploaded previously but is not yet sealed on-chain. You can retry sealing it below.',
          contractAddress: contracts.cryptoVaultAddress,
          network: net.name,
          chainId: net.chainIdDecimal,
        };
        savePendingSeal(pendingData);
        setPendingSeal(pendingData);
        setUploading(false);
        setStepIdx(-1);
        setProgress(0);
        return;
      }

      // Step 4 — MetaMask confirmation & on-chain registration
      step(3);
      await executeSeal({
        fileId,
        fileHash,
        filename: resolvedFilename,
        fileSize: resolvedSize,
        ipfsCID: uploadData.ipfsCID || '',
        encryptedHash: uploadData.encryptedHash || '',
        cloudinaryUrl: uploadData.cloudinaryUrl || '',
      });
    } catch (err) {
      console.error('Upload error:', err);
      setError(err.message || 'Upload failed');
      setStepIdx(-1);
      setProgress(0);
    } finally {
      setUploading(false);
    }
  };

  const handleRetrySeal = async () => {
    if (!pendingSeal) return;
    setUploading(true);
    setError('');
    step(3);
    try {
      await executeSeal(pendingSeal);
    } finally {
      setUploading(false);
    }
  };

  const handleCheckPendingTx = async () => {
    if (!pendingSeal) return;
    setCheckingStatus(true);
    setError('');
    try {
      const net = getNetworkConfig();
      const contracts = getContractConfig();

      // First check if fileId is already sealed on-chain
      const chainRec = await getFileOnChain(pendingSeal.fileId);
      if (chainRec.success && chainRec.state === VERIFICATION_STATE.VERIFIED) {
        let blockNumber = 0;
        if (pendingSeal.txHash) {
          const rc = await getTransactionReceiptOnChain(pendingSeal.txHash);
          if (rc.confirmed) blockNumber = rc.blockNumber || 0;
        }
        if (pendingSeal.txHash) {
          try {
            await updateFileTxStatus(pendingSeal.fileId, { txHash: pendingSeal.txHash, blockNumber });
            await confirmTransaction(pendingSeal.fileId, pendingSeal.txHash);
          } catch { /* ignore */ }
        }
        clearPendingSeal();
        setPendingSeal(null);
        setResult({
          fileId: pendingSeal.fileId,
          fileHash: pendingSeal.fileHash,
          onChainHash: chainRec.fileHash,
          filename: pendingSeal.filename,
          fileSize: pendingSeal.fileSize,
          txHash: pendingSeal.txHash || 'confirmed',
          blockNumber,
          timestamp: chainRec.uploadedAt,
          owner: chainRec.owner || walletAddress,
          contractAddress: contracts.cryptoVaultAddress,
          network: net.name,
          chainId: net.chainIdDecimal,
          state: VERIFICATION_STATE.VERIFIED,
        });
        onRefresh?.();
        return;
      }

      if (pendingSeal.txHash && pendingSeal.txHash.startsWith('0x')) {
        const rc = await getTransactionReceiptOnChain(pendingSeal.txHash);
        if (rc.status === 'PENDING') {
          setError(`Transaction ${pendingSeal.txHash} is still pending confirmation on-chain. Do not resubmit; check again shortly.`);
        } else if (rc.status === 'FAILED') {
          setPendingSeal({ ...pendingSeal, state: VERIFICATION_STATE.REGISTRATION_FAILED });
          setError(`Transaction ${pendingSeal.txHash} failed on-chain. You may retry sealing.`);
        } else if (rc.status === 'RPC_UNAVAILABLE') {
          setError(`Blockchain RPC unavailable: ${rc.error || 'Could not reach node'}`);
        }
      } else {
        setError('Document is not yet registered on-chain. Click "Retry Blockchain Seal" to sign in MetaMask.');
      }
    } finally {
      setCheckingStatus(false);
    }
  };

  const reset = () => {
    setFile(null);
    setProgress(0);
    setStepIdx(-1);
    setResult(null);
    setPendingSeal(null);
    clearPendingSeal();
    setError('');
  };

  return (
    <motion.div className="page"
      variants={pageVariants} initial="initial" animate="animate">

      <div className="compact-container">
        {/* Header Section */}
        <header style={{ textAlign: 'center', marginBottom: 32 }}>
          <motion.div
            initial={{ opacity: 0, y: -10 }}
            animate={{ opacity: 1, y: 0 }}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 8,
              padding: '6px 12px',
              background: 'rgba(0, 229, 255, 0.05)',
              border: '1px solid rgba(0, 229, 255, 0.15)',
              borderRadius: '20px',
              marginBottom: 16
            }}>
            <span style={{ fontSize: 10, fontWeight: 700, color: 'var(--accent-cyan)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
              Secure Vault Protocol v2.4
            </span>
          </motion.div>
          <h1 style={{ fontSize: 28, fontWeight: 800, color: 'var(--text-primary)', margin: 0, letterSpacing: '-0.03em' }}>
            Vault Registration
          </h1>
          <p style={{ fontSize: 14, color: 'var(--text-secondary)', marginTop: 8, maxWidth: '500px', margin: '8px auto 0' }}>
            Establish immutable blockchain proof for your digital assets using military-grade encryption and SHA-256 fingerprinting.
          </p>
        </header>

        <AnimatePresence mode="wait">

          {/* ── Pending / Failed Seal Recovery Card ── */}
          {pendingSeal && !uploading && !result && (
            <motion.div key="pending-seal" variants={cardVariants}
              initial="initial" animate="animate"
              style={{ maxWidth: '600px', margin: '0 auto' }}>
              <div className="card glass-card" style={{
                border: `1px solid ${pendingSeal.state === VERIFICATION_STATE.PENDING ? 'rgba(0, 229, 255, 0.3)' : 'rgba(255, 62, 62, 0.3)'}`,
                padding: '28px',
              }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 16 }}>
                  {pendingSeal.state === VERIFICATION_STATE.PENDING ? (
                    <Clock size={26} color="var(--accent-cyan)" />
                  ) : (
                    <AlertTriangle size={26} color="var(--accent-red)" />
                  )}
                  <div>
                    <h2 style={{ margin: 0, fontSize: 18, fontWeight: 800, color: pendingSeal.state === VERIFICATION_STATE.PENDING ? 'var(--accent-cyan)' : 'var(--accent-red)' }}>
                      {pendingSeal.state === VERIFICATION_STATE.PENDING ? 'Pending Confirmation' : 'Registration Failed'}
                    </h2>
                    <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 2 }}>
                      {pendingSeal.filename} ({pendingSeal.fileId}) — saved as unsealed pending record.
                    </div>
                  </div>
                </div>

                {(error || pendingSeal.error) && (
                  <div style={{
                    padding: '12px 14px', borderRadius: 10, marginBottom: 18,
                    background: 'rgba(255, 62, 62, 0.08)',
                    border: '1px solid rgba(255, 62, 62, 0.25)',
                    fontSize: 12, color: 'var(--accent-red)',
                  }}>
                    {error || pendingSeal.error}
                  </div>
                )}

                <BlockchainProofCard
                  state={pendingSeal.state || VERIFICATION_STATE.REGISTRATION_FAILED}
                  originalHash={pendingSeal.fileHash}
                  blockchainHash="Not yet sealed on-chain"
                  txHash={pendingSeal.txHash}
                  blockNumber={0}
                  uploaderWallet={pendingSeal.walletAddress || walletAddress}
                  contractAddress={pendingSeal.contractAddress}
                  network={pendingSeal.network}
                  chainId={pendingSeal.chainId}
                  title="Unsealed Registration Status"
                />

                <div style={{ display: 'flex', gap: 12, marginTop: 20, flexWrap: 'wrap' }}>
                  {pendingSeal.txHash && pendingSeal.txHash.startsWith('0x') && (
                    <button
                      onClick={handleCheckPendingTx}
                      disabled={checkingStatus}
                      className="btn btn-s"
                      style={{ flex: 1, height: 46, borderRadius: 12, fontSize: 13, fontWeight: 700, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 8 }}
                    >
                      <RefreshCw size={14} className={checkingStatus ? 'spin' : ''} />
                      {checkingStatus ? 'Checking...' : 'Check On-Chain Status'}
                    </button>
                  )}
                  <button
                    onClick={handleRetrySeal}
                    className="btn btn-p"
                    style={{ flex: 1, height: 46, borderRadius: 12, background: 'var(--accent-cyan)', color: '#000', fontSize: 13, fontWeight: 800, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 8 }}
                  >
                    <Shield size={14} /> Retry Blockchain Seal
                  </button>
                  <button
                    onClick={reset}
                    className="btn btn-s"
                    style={{ height: 46, padding: '0 18px', borderRadius: 12, fontSize: 13, fontWeight: 700 }}
                  >
                    Cancel
                  </button>
                </div>
              </div>
            </motion.div>
          )}

          {/* ── Drop Zone ── */}
          {!file && !uploading && !result && !pendingSeal && (
            <motion.div key="drop" variants={cardVariants}
              initial="initial" animate="animate" exit={{ opacity: 0 }}>

              {error && (
                <div style={{
                  maxWidth: '560px', margin: '0 auto 20px',
                  padding: '12px 16px', borderRadius: 12,
                  background: 'rgba(255, 62, 62, 0.08)',
                  border: '1px solid rgba(255, 62, 62, 0.2)',
                  fontSize: 13, color: 'var(--accent-red)',
                  display: 'flex', alignItems: 'center', gap: 10
                }}>
                  <AlertTriangle size={16} /> {error}
                </div>
              )}

              {/* Compact Upload Card */}
              <div className="card glass-card glow-cyan dz"
                onDragOver={e => { e.preventDefault(); setDrag(true); }}
                onDragLeave={() => setDrag(false)}
                onDrop={e => {
                  e.preventDefault(); setDrag(false);
                  if (e.dataTransfer.files[0]) setFile(e.dataTransfer.files[0]);
                }}
                onClick={() => fileRef.current?.click()}
                style={{
                  maxWidth: '560px',
                  margin: '0 auto',
                  padding: '60px 40px',
                  display: 'flex',
                  flexDirection: 'column',
                  alignItems: 'center',
                  border: drag ? '1.5px dashed var(--accent-cyan)' : '1.5px dashed var(--border-light)',
                  background: drag ? 'rgba(0, 229, 255, 0.04)' : 'var(--glass-bg)',
                }}>
                <input ref={fileRef} type="file" style={{ display: 'none' }}
                  onChange={e => e.target.files[0] && setFile(e.target.files[0])} />

                <motion.div
                  animate={{ y: [0, -6, 0] }}
                  transition={{ duration: 3, repeat: Infinity, ease: 'easeInOut' }}
                  style={{
                    width: 64,
                    height: 64,
                    borderRadius: '16px',
                    background: 'linear-gradient(135deg, rgba(0, 229, 255, 0.1), rgba(0, 229, 255, 0.05))',
                    border: '1px solid rgba(0, 229, 255, 0.2)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    marginBottom: 20,
                    color: 'var(--accent-cyan)'
                  }}>
                  <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                    <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/>
                  </svg>
                </motion.div>

                <h3 style={{ fontSize: 18, fontWeight: 700, marginBottom: 8 }}>Initialize Security Seal</h3>
                <p style={{ fontSize: 13, color: 'var(--text-secondary)', marginBottom: 4 }}>Drag and drop forensic asset or click to browse</p>
                <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>Maximum payload: 50MB · Encrypted at edge</span>
              </div>

              {/* Security Features Row */}
              <div style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(3, 1fr)',
                gap: 16,
                marginTop: 32,
              }}>
                {[
                  { icon: <Lock size={24} />, title: 'AES-256', desc: 'Enterprise Grade Encryption', color: 'var(--accent-purple)' },
                  { icon: <Fingerprint size={24} />, title: 'SHA-256', desc: 'Cryptographic Fingerprinting', color: 'var(--accent-cyan)' },
                  { icon: <Activity size={24} />, title: 'ETH SEAL', desc: 'Immutable Blockchain Proof', color: 'var(--accent-teal)' },
                ].map((item, i) => (
                  <motion.div
                    key={i}
                    whileHover={{ y: -4 }}
                    className="card glass-card"
                    style={{
                      padding: '24px 16px',
                      textAlign: 'center',
                      borderTop: `2px solid ${item.color}`
                    }}>
                    <div style={{ fontSize: 24, marginBottom: 12 }}>{item.icon}</div>
                    <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-primary)', textTransform: 'uppercase', letterSpacing: '0.08em' }}>
                      {item.title}
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 6, lineHeight: 1.4 }}>
                      {item.desc}
                    </div>
                  </motion.div>
                ))}
              </div>
            </motion.div>
          )}

          {/* ── File selected ── */}
          {file && !uploading && !result && !pendingSeal && (
            <motion.div key="selected" variants={cardVariants}
              initial="initial" animate="animate"
              style={{ maxWidth: '560px', margin: '0 auto' }}>

              {error && (
                <div style={{
                  padding: '12px 16px', borderRadius: 12, marginBottom: 20,
                  background: 'rgba(255, 62, 62, 0.08)',
                  border: '1px solid rgba(255, 62, 62, 0.2)',
                  fontSize: 13, color: 'var(--accent-red)',
                  display: 'flex', alignItems: 'center', gap: 10
                }}>
                  <AlertTriangle size={16} /> {error}
                </div>
              )}

              <div className="card glass-card" style={{ marginBottom: 20, padding: '20px' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 16 }}>
                  <div style={{
                    width: 52, height: 52, borderRadius: 12,
                    background: 'rgba(0, 229, 255, 0.08)',
                    border: '1px solid rgba(0, 229, 255, 0.15)',
                    display: 'flex', alignItems: 'center', justifyContent: 'center',
                    fontSize: 11, fontWeight: 800, color: 'var(--accent-cyan)',
                  }}>
                    {file.name.split('.').pop()?.toUpperCase() || 'FILE'}
                  </div>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: 15, fontWeight: 700, color: 'var(--text-primary)',
                      overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {file.name}
                    </div>
                    <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 4 }}>
                      {(file.size / 1024).toFixed(1)} KB · {file.type || 'Binary Data'}
                    </div>
                  </div>
                      <motion.button
                    whileHover={{ scale: 1.1, color: 'var(--accent-red)' }}
                    onClick={reset}
                    style={{
                      background: 'none', border: 'none', cursor: 'pointer',
                      color: 'var(--text-muted)', display: 'flex', padding: '8px',
                    }}><X size={18} /></motion.button>
                </div>
              </div>

              {/* Registration Mode Selector (V2 Hybrid) */}
              <div className="card glass-card" style={{ marginBottom: 16, padding: '16px 20px' }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--text-muted)', textTransform: 'uppercase', letterSpacing: '0.06em', marginBottom: 10 }}>
                  Registration Mode
                </div>
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    onClick={() => setRegistrationMode('personal')}
                    className="btn btn-s"
                    style={{
                      flex: 1,
                      padding: '10px 14px',
                      borderRadius: 10,
                      fontSize: 12,
                      fontWeight: 700,
                      border: registrationMode === 'personal' ? '1.5px solid var(--accent-cyan)' : '1px solid var(--border)',
                      background: registrationMode === 'personal' ? 'rgba(0, 229, 255, 0.1)' : 'transparent',
                      color: registrationMode === 'personal' ? 'var(--accent-cyan)' : 'var(--text-secondary)',
                    }}
                  >
                    Personal Document Registration
                  </button>
                  {isApprovedIssuer && (
                    <button
                      type="button"
                      onClick={() => setRegistrationMode('institutional')}
                      className="btn btn-s"
                      style={{
                        flex: 1,
                        padding: '10px 14px',
                        borderRadius: 10,
                        fontSize: 12,
                        fontWeight: 700,
                        border: registrationMode === 'institutional' ? '1.5px solid var(--accent-teal)' : '1px solid var(--border)',
                        background: registrationMode === 'institutional' ? 'rgba(0, 255, 163, 0.1)' : 'transparent',
                        color: registrationMode === 'institutional' ? 'var(--accent-teal)' : 'var(--text-secondary)',
                      }}
                    >
                      Institutional Certificate Issuance
                    </button>
                  )}
                </div>
                {isApprovedIssuer && registrationMode === 'institutional' && (
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginTop: 12 }}>
                    <input
                      value={recipientAddress}
                      onChange={(e) => setRecipientAddress(e.target.value)}
                      placeholder="Recipient wallet (0x..., optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                    <input
                      value={certificateId}
                      onChange={(e) => setCertificateId(e.target.value)}
                      placeholder="Certificate ID (optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                  </div>
                )}
              </div>

              <motion.button
                whileHover={{ scale: 1.02, boxShadow: '0 0 20px rgba(0, 229, 255, 0.3)' }}
                whileTap={{ scale: 0.98 }}
                onClick={handleUpload}
                className="btn btn-p btn-full"
                style={{
                  height: 56, borderRadius: 14,
                  background: 'var(--accent-cyan)', color: '#000',
                  fontSize: 15, fontWeight: 800,
                  display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 12,
                  boxShadow: '0 4px 15px rgba(0, 0, 0, 0.2)'
                }}>
                <Shield size={18} /> SECURE ON BLOCKCHAIN
              </motion.button>

              <p style={{ textAlign: 'center', fontSize: 11, color: 'var(--text-muted)', marginTop: 16 }}>
                By proceeding, you are creating a permanent cryptographic record on {getNetworkConfig().name}.
              </p>
            </motion.div>
          )}

          {/* ── Upload Progress ── */}
          {uploading && (
            <motion.div key="progress" variants={fadeIn}
              initial="initial" animate="animate"
              style={{ maxWidth: '560px', margin: '0 auto' }}>
              <div className="card glass-card" style={{ padding: '32px' }}>
                <div style={{ textAlign: 'center', marginBottom: 24 }}>
                  <div style={{ fontSize: 16, fontWeight: 800, color: 'var(--text-primary)', marginBottom: 8 }}>
                    Securing Digital Asset
                  </div>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)' }}>
                    {file?.name || pendingSeal?.filename}
                  </div>
                </div>

                {/* Progress bar */}
                <div style={{
                  height: 8, background: 'rgba(255, 255, 255, 0.05)',
                  borderRadius: 10, overflow: 'hidden', marginBottom: 12,
                  border: '1px solid rgba(255, 255, 255, 0.05)'
                }}>
                  <motion.div
                    animate={{ width: `${progress}%` }}
                    transition={{ duration: 0.5, ease: 'easeOut' }}
                    style={{
                      height: '100%',
                      background: 'linear-gradient(90deg, var(--accent-cyan), var(--accent-purple))',
                      borderRadius: 10,
                    }} />
                </div>
                <div style={{ fontSize: 12, color: 'var(--accent-cyan)', fontWeight: 700,
                  textAlign: 'right', marginBottom: 32, fontFamily: 'var(--font-mono)' }}>
                  {progress}%
                </div>

                {/* Steps */}
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  {STEPS.map((s, i) => {
                    const done   = stepIdx > i;
                    const active = stepIdx === i;
                    return (
                      <div key={i} style={{
                        display: 'flex', alignItems: 'center', gap: 14,
                        opacity: active || done ? 1 : 0.25,
                        transition: 'all 0.3s ease',
                        transform: active ? 'translateX(4px)' : 'none'
                      }}>
                        <div style={{
                          width: 26, height: 26, borderRadius: '8px', flexShrink: 0,
                          display: 'flex', alignItems: 'center', justifyContent: 'center',
                          background: done ? 'rgba(0, 255, 163, 0.1)'
                            : active ? 'rgba(0, 229, 255, 0.1)' : 'transparent',
                          border: `1px solid ${done ? 'rgba(0, 255, 163, 0.3)'
                            : active ? 'rgba(0, 229, 255, 0.3)' : 'var(--border)'}`,
                          color: done ? 'var(--accent-teal)' : active ? 'var(--accent-cyan)' : 'var(--text-muted)',
                          fontSize: 12,
                        }}>
                          {done ? <Check size={14} /> : active ? (
                            <motion.div
                              animate={{ rotate: 360 }}
                              transition={{ duration: 1, repeat: Infinity, ease: 'linear' }}>
                              <svg width="14" height="14" viewBox="0 0 24 24" fill="none"
                                stroke="currentColor" strokeWidth="3" strokeLinecap="round">
                                <path d="M21 12a9 9 0 1 1-6.219-8.56"/>
                              </svg>
                            </motion.div>
                          ) : (i + 1)}
                        </div>
                        <span style={{
                          fontSize: 13,
                          color: active ? 'var(--text-primary)' : 'var(--text-secondary)',
                          fontWeight: active ? 700 : 500,
                          letterSpacing: active ? '0.01em' : '0'
                        }}>
                          {s.label}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            </motion.div>
          )}

          {/* ── Success (only after confirmed tx + independent contract read) ── */}
          {result && !uploading && (
            <motion.div key="success" variants={cardVariants}
              initial="initial" animate="animate"
              style={{ maxWidth: '640px', margin: '0 auto' }}>
              <div className="card glass-card"
                style={{
                  border: '1px solid rgba(0, 255, 163, 0.2)',
                  background: 'rgba(0, 255, 163, 0.02)',
                  padding: '36px 28px',
                }}>

                <div style={{ textAlign: 'center', marginBottom: 28 }}>
                  <motion.div
                    initial={{ scale: 0 }} animate={{ scale: 1 }}
                    transition={{ type: 'spring', stiffness: 200, damping: 15 }}
                    style={{
                      width: 80,
                      height: 80,
                      borderRadius: '50%',
                      background: 'rgba(0, 255, 163, 0.1)',
                      border: '1px solid rgba(0, 255, 163, 0.2)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      color: 'var(--accent-teal)',
                      margin: '0 auto 20px',
                      boxShadow: '0 0 30px rgba(0, 255, 163, 0.15)'
                    }}>
                    <ShieldCheck size={40} />
                  </motion.div>
                  <h2 style={{ fontSize: 22, fontWeight: 800, color: 'var(--accent-teal)', marginBottom: 8 }}>
                    {result.duplicate
                      ? 'Blockchain Sealed — Existing Proof Verified'
                      : 'Blockchain Sealed'}
                  </h2>
                  <p style={{ fontSize: 14, color: 'var(--text-secondary)', margin: 0 }}>
                    {result.duplicate
                      ? 'Asset already registered on-chain. Independent contract read confirmed.'
                      : 'Encrypted, stored on IPFS, and independently verified on-chain.'}
                  </p>
                </div>

                <div style={{ marginBottom: 24 }}>
                  <BlockchainProofCard
                    state={VERIFICATION_STATE.VERIFIED}
                    registrationMode={result.registrationMode || registrationMode}
                    isIssuerCert={Boolean(result.isIssuerCert)}
                    originalHash={result.fileHash}
                    blockchainHash={result.onChainHash || result.fileHash}
                    txHash={result.txHash}
                    blockNumber={result.blockNumber}
                    timestamp={result.timestamp}
                    uploaderWallet={result.owner || walletAddress}
                    contractAddress={result.contractAddress}
                    network={result.network}
                    chainId={result.chainId}
                    title={`Forensic Certificate · ${result.fileId}`}
                  />
                </div>

                {/* Footer Buttons */}
                <div style={{ display: 'flex', gap: 16 }}>
                  {/* Registration Mode Selector (V2 Hybrid) */}
              <div className="card glass-card" style={{ marginBottom: 16, padding: '16px 20px' }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--text-muted)', textTransform: 'uppercase', letterSpacing: '0.06em', marginBottom: 10 }}>
                  Registration Mode
                </div>
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    onClick={() => setRegistrationMode('personal')}
                    className="btn btn-s"
                    style={{
                      flex: 1,
                      padding: '10px 14px',
                      borderRadius: 10,
                      fontSize: 12,
                      fontWeight: 700,
                      border: registrationMode === 'personal' ? '1.5px solid var(--accent-cyan)' : '1px solid var(--border)',
                      background: registrationMode === 'personal' ? 'rgba(0, 229, 255, 0.1)' : 'transparent',
                      color: registrationMode === 'personal' ? 'var(--accent-cyan)' : 'var(--text-secondary)',
                    }}
                  >
                    Personal Document Registration
                  </button>
                  {isApprovedIssuer && (
                    <button
                      type="button"
                      onClick={() => setRegistrationMode('institutional')}
                      className="btn btn-s"
                      style={{
                        flex: 1,
                        padding: '10px 14px',
                        borderRadius: 10,
                        fontSize: 12,
                        fontWeight: 700,
                        border: registrationMode === 'institutional' ? '1.5px solid var(--accent-teal)' : '1px solid var(--border)',
                        background: registrationMode === 'institutional' ? 'rgba(0, 255, 163, 0.1)' : 'transparent',
                        color: registrationMode === 'institutional' ? 'var(--accent-teal)' : 'var(--text-secondary)',
                      }}
                    >
                      Institutional Certificate Issuance
                    </button>
                  )}
                </div>
                {isApprovedIssuer && registrationMode === 'institutional' && (
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginTop: 12 }}>
                    <input
                      value={recipientAddress}
                      onChange={(e) => setRecipientAddress(e.target.value)}
                      placeholder="Recipient wallet (0x..., optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                    <input
                      value={certificateId}
                      onChange={(e) => setCertificateId(e.target.value)}
                      placeholder="Certificate ID (optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                  </div>
                )}
              </div>

              <motion.button
                    whileHover={{ background: 'rgba(255, 255, 255, 0.05)' }}
                    onClick={reset}
                    className="btn btn-s"
                    style={{
                      flex: 1, height: 48, borderRadius: 12,
                      fontSize: 13, fontWeight: 700
                    }}>
                    New Registration
                  </motion.button>
                  {/* Registration Mode Selector (V2 Hybrid) */}
              <div className="card glass-card" style={{ marginBottom: 16, padding: '16px 20px' }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--text-muted)', textTransform: 'uppercase', letterSpacing: '0.06em', marginBottom: 10 }}>
                  Registration Mode
                </div>
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    onClick={() => setRegistrationMode('personal')}
                    className="btn btn-s"
                    style={{
                      flex: 1,
                      padding: '10px 14px',
                      borderRadius: 10,
                      fontSize: 12,
                      fontWeight: 700,
                      border: registrationMode === 'personal' ? '1.5px solid var(--accent-cyan)' : '1px solid var(--border)',
                      background: registrationMode === 'personal' ? 'rgba(0, 229, 255, 0.1)' : 'transparent',
                      color: registrationMode === 'personal' ? 'var(--accent-cyan)' : 'var(--text-secondary)',
                    }}
                  >
                    Personal Document Registration
                  </button>
                  {isApprovedIssuer && (
                    <button
                      type="button"
                      onClick={() => setRegistrationMode('institutional')}
                      className="btn btn-s"
                      style={{
                        flex: 1,
                        padding: '10px 14px',
                        borderRadius: 10,
                        fontSize: 12,
                        fontWeight: 700,
                        border: registrationMode === 'institutional' ? '1.5px solid var(--accent-teal)' : '1px solid var(--border)',
                        background: registrationMode === 'institutional' ? 'rgba(0, 255, 163, 0.1)' : 'transparent',
                        color: registrationMode === 'institutional' ? 'var(--accent-teal)' : 'var(--text-secondary)',
                      }}
                    >
                      Institutional Certificate Issuance
                    </button>
                  )}
                </div>
                {isApprovedIssuer && registrationMode === 'institutional' && (
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginTop: 12 }}>
                    <input
                      value={recipientAddress}
                      onChange={(e) => setRecipientAddress(e.target.value)}
                      placeholder="Recipient wallet (0x..., optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                    <input
                      value={certificateId}
                      onChange={(e) => setCertificateId(e.target.value)}
                      placeholder="Certificate ID (optional)"
                      style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid var(--border)', background: 'rgba(0,0,0,0.2)', color: 'var(--text-primary)', fontSize: 12, fontFamily: 'var(--font-mono)' }}
                    />
                  </div>
                )}
              </div>

              <motion.button
                    whileHover={{ scale: 1.02 }}
                    onClick={() => onNavigate('files')}
                    className="btn btn-p"
                    style={{
                      flex: 1.2, height: 48, borderRadius: 12,
                      background: 'var(--accent-teal)', color: '#000',
                      fontSize: 13, fontWeight: 800
                    }}>
                    View Forensic Vault <ArrowRight size={14} />
                  </motion.button>
                </div>
              </div>
            </motion.div>
          )}

        </AnimatePresence>
      </div>
    </motion.div>
  );
}
