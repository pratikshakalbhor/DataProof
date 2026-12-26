import { useState } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import '../styles/Login.css';
import { scalePop, cardVariants, staggerContainer, fadeIn } from '../utils/animations';
import { CheckCircle, Lock, AlertTriangle, ArrowRight, ShieldCheck } from 'lucide-react';
import { ethers } from 'ethers';
import { requestNonce, verifySignature } from '../utils/api';
import { getNetworkConfig } from '../utils/blockchain';

const WALLETS = [
  {
    id: 'metamask',
    name: 'Connect with MetaMask',
    desc: 'Connect using browser extension',
    icon: (
      <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
        <rect x="2" y="5" width="20" height="14" rx="2"/><line x1="2" y1="10" x2="22" y2="10"/>
      </svg>
    ),
    popular: true,
  }
];

export default function Login({ onConnected }) {
  const [status,           setStatus]           = useState('idle');
  const [connectingWallet, setConnectingWallet] = useState('');
  const [error,            setError]            = useState('');
  const [address,          setAddress]          = useState('');
  const [isConnecting,     setIsConnecting]     = useState(false);

  const connectAndSignIn = async () => {
    if (isConnecting) return;
    setIsConnecting(true);
    setStatus('connecting');
    setConnectingWallet('MetaMask');
    setError('');

    try {
      if (!window.ethereum || !window.ethereum.isMetaMask) {
        setError('MetaMask not found. Please install MetaMask browser extension.');
        setIsConnecting(false);
        setStatus('error');
        return;
      }

      // Step 1: Connect MetaMask and request accounts
      try {
        await window.ethereum.request({
          method: 'wallet_requestPermissions',
          params: [{ eth_accounts: {} }],
        });
      } catch (err) {
        if (err.code === 4001) throw err;
      }

      const accounts = await window.ethereum.request({ method: 'eth_requestAccounts' });
      if (!accounts.length) throw new Error('No accounts found. Please unlock MetaMask.');

      const walletAddr = accounts[0];
      setAddress(walletAddr);

      // Step 2: Ensure Sepolia network
      const net = getNetworkConfig();
      const expectedChainId = net.chainIdHex;
      const currentChainId = await window.ethereum.request({ method: 'eth_chainId' });
      if (currentChainId !== expectedChainId) {
        try {
          await window.ethereum.request({
            method: 'wallet_switchEthereumChain',
            params: [{ chainId: expectedChainId }],
          });
        } catch (switchError) {
          if (switchError.code === 4902) {
            await window.ethereum.request({
              method: 'wallet_addEthereumChain',
              params: [{
                chainId: expectedChainId,
                chainName: 'Local Hardhat',
                nativeCurrency: { name: 'ETH', symbol: 'ETH', decimals: 18 },
                rpcUrls: ['http://127.0.0.1:8545'],
                blockExplorerUrls: [],
              }],
            });
          } else {
            setError('Please switch to the Sepolia Testnet in MetaMask to proceed.');
            setIsConnecting(false);
            setStatus('error');
            return;
          }
        }
      }

      // Step 3: Request nonce from backend (EIP-4361)
      setConnectingWallet('Requesting nonce...');
      const nonceData = await requestNonce(walletAddr, net.chainIdDecimal);
      const siweMessage = nonceData.message;

      // Step 4: Sign the SIWE message with MetaMask
      setConnectingWallet('Signing with MetaMask...');
      const provider = new ethers.BrowserProvider(window.ethereum);
      const signer = await provider.getSigner();
      const signature = await signer.signMessage(siweMessage);

      // Step 5: Verify signature with backend and get JWT
      setConnectingWallet('Verifying signature...');
      const verifyData = await verifySignature(siweMessage, signature);

      // Store JWT token
      if (verifyData.token) {
        localStorage.setItem('dp_token', verifyData.token);
        localStorage.setItem('dp_address', walletAddr);
        localStorage.setItem('dp_expiresAt', verifyData.expiresAt);
      }

      setStatus('connected');
      setTimeout(() => onConnected(walletAddr), 1000);
    } catch (err) {
      if (err.code === 4001) {
        setError('Connection rejected. Please approve in MetaMask.');
      } else if (err.code === -32002) {
        setError('MetaMask already processing. Please open MetaMask manually.');
      } else {
        setError(err.message || 'Connection failed');
      }
      setStatus('error');
    } finally {
      setIsConnecting(false);
    }
  };

  const reset = () => { 
    setStatus('idle'); 
    setError(''); 
  };

  return (
    <div className="login-page">
      <section className="login-hero">
        <div className="login-hero-inner">
          <div className="login-brand">
            <img src="/logo.jpg" alt="DataProof logo" />
            <div>
              <div className="login-brand-name">DataProof</div>
              <div className="login-brand-sub">Digital Forensics Platform</div>
            </div>
          </div>

          <div className="login-kicker">Blockchain-Verified Integrity</div>
          <h1>Prove document integrity.<br /><span>Detect tampering.</span></h1>
          <p>
            DataProof creates cryptographic evidence for your files using SHA-256 hashing and on-chain registration.
            Verify authenticity, track forensic events, and preserve a defensible chain of custody.
          </p>

          <div className="login-hero-actions">
            <div className="hero-pill"><ShieldCheck size={15} /> Immutable proof records</div>
            <div className="hero-pill"><Lock size={15} /> Encrypted storage</div>
            <div className="hero-pill"><CheckCircle size={15} /> On-chain verification</div>
          </div>

          <div className="login-features">
            <div className="login-feature">
              <div className="login-feature-icon"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M16 13H8M16 17H8"/></svg></div>
              <h3>Register Evidence</h3>
              <p>Hash and seal documents with verifiable blockchain records.</p>
            </div>
            <div className="login-feature">
              <div className="login-feature-icon"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.35-4.35"/><path d="m9 11 2 2 4-4"/></svg></div>
              <h3>Verify Integrity</h3>
              <p>Compare hashes and confirm whether a file was altered.</p>
            </div>
            <div className="login-feature">
              <div className="login-feature-icon"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg></div>
              <h3>Forensic Trail</h3>
              <p>Maintain audit-ready proof for investigations and compliance.</p>
            </div>
          </div>

          <div className="login-visual" aria-hidden="true">
            <div className="scan-line" />
            <div className="login-visual-header">
              <div className="login-visual-title">verification_session.log</div>
              <div className="login-visual-badge">Integrity Scan</div>
            </div>
            <div className="hash-row"><span className="label">Document fingerprint</span><span className="val">sha256: 8f3a...c91d</span><span className="ok">COMPUTED</span></div>
            <div className="hash-row"><span className="label">Merkle proof</span><span className="val">root: 0x7b2e...4af1</span><span className="ok">READY</span></div>
            <div className="hash-row"><span className="label">Blockchain record</span><span className="val">sepolia / verified</span><span className="ok">SEALED</span></div>
          </div>
        </div>
      </section>

      <section className="login-panel">
        <motion.div className="login-card" variants={cardVariants} initial="initial" animate="animate">
          <div style={{ marginBottom: 24 }}>
            <div style={{ fontSize: 11, color: '#9CA39B', textTransform: 'uppercase', letterSpacing: '0.12em', marginBottom: 10 }}>Secure Access</div>
          </div>

          <AnimatePresence mode="wait">
            {status === 'idle' && (
              <motion.div key="idle" variants={fadeIn} initial="initial" animate="animate" exit={{ opacity: 0, y: -10 }}>
                <div className="login-heading">Connect & Sign In</div>
                <div className="login-subheading">
                  Authenticate with Ethereum (EIP-4361) to access your forensic workspace.
                </div>

                <motion.div className="wallet-options" variants={staggerContainer} initial="initial" animate="animate">
                  {WALLETS.map(w => (
                    <motion.button
                      key={w.id}
                      className="wallet-btn"
                      variants={cardVariants}
                      whileHover={{ y: -2 }}
                      whileTap={{ scale: 0.98 }}
                      onClick={connectAndSignIn}
                    >
                      <span className="wallet-btn-icon">{w.icon}</span>
                      <div className="wallet-btn-info">
                        <div className="wallet-btn-name">
                          {w.name}
                          {w.popular && <span className="popular-badge">EIP-4361</span>}
                        </div>
                        <div className="wallet-btn-desc">{w.desc}</div>
                      </div>
                      <motion.span className="wallet-btn-arrow" whileHover={{ x: 4 }}><ArrowRight size={16} /></motion.span>
                    </motion.button>
                  ))}
                </motion.div>

                <motion.div variants={fadeIn} initial="initial" animate="animate" transition={{ delay: 0.4 }}>
                  <div className="login-divider">
                    <div className="login-divider-line" />
                    <span className="login-divider-text">Secured by</span>
                    <div className="login-divider-line" />
                  </div>
                  <div className="security-info">
                    <span className="security-info-icon"><Lock size={16} /></span>
                    <span className="security-info-text">
                      <strong>Non-custodial</strong> — We never store your private keys.{' '}
                      <strong>EIP-4361</strong> signature, <strong>AES-256-GCM</strong> encryption, and Ethereum-anchored proof records.
                    </span>
                  </div>
                  <div className="login-footer">By connecting, you authorize a wallet signature for authentication only. No blockchain transaction is sent during sign-in.</div>
                </motion.div>
              </motion.div>
            )}

            {status === 'connecting' && (
              <motion.div key="connecting" variants={scalePop} initial="initial" animate="animate" className="connecting-state">
                <motion.div
                  style={{ width: 48, height: 48, border: '2px solid #343B34', borderTopColor: '#B5F23D', borderRadius: '50%', margin: '0 auto 18px' }}
                  animate={{ rotate: 360 }}
                  transition={{ duration: 0.75, repeat: Infinity, ease: 'linear' }}
                />
                <div className="connecting-name">{connectingWallet}</div>
                <div className="connecting-desc">Check your wallet for signature request...</div>
              </motion.div>
            )}

            {status === 'connected' && (
              <motion.div key="connected" variants={scalePop} initial="initial" animate="animate" className="connected-state">
                <motion.div
                  className="connected-check"
                  initial={{ scale: 0, rotate: -180 }}
                  animate={{ scale: 1, rotate: 0 }}
                  transition={{ duration: 0.5, ease: [0.16, 1, 0.3, 1] }}
                ><CheckCircle size={48} /></motion.div>
                <motion.div initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: 0.2 }}>
                  <div style={{ fontSize: 20, fontWeight: 700, color: '#8BE08A', marginBottom: 8 }}>Authenticated</div>
                  <div className="connected-address">{address.slice(0, 6)}...{address.slice(-4)}</div>
                  <div style={{ fontSize: 12, color: '#9CA39B', fontFamily: 'var(--font-mono)' }}>
                    Redirecting to Dashboard...
                  </div>
                </motion.div>
              </motion.div>
            )}

            {status === 'error' && (
              <motion.div key="error" variants={cardVariants} initial="initial" animate="animate">
                <div className="login-heading">Authentication Failed</div>
                <motion.div
                  initial={{ opacity: 0, x: -10 }} animate={{ opacity: 1, x: 0 }}
                  style={{
                    background: 'rgba(240,106,106,.08)', border: '1px solid rgba(240,106,106,.25)',
                    borderRadius: '10px', padding: '14px 16px', marginBottom: 16,
                    fontSize: 12, color: '#FF9A9A',
                    fontFamily: 'var(--font-mono)', lineHeight: 1.6,
                  }}
                >
                  <AlertTriangle size={14} style={{ marginRight: 6, verticalAlign: 'text-bottom' }} /> {error}
                </motion.div>
                {error.includes('not installed') && (
                  <a
                    href="https://metamask.io/download/"
                    target="_blank" rel="noreferrer"
                    className="btn btn-primary btn-full"
                    style={{ marginBottom: 10, textDecoration: 'none', justifyContent: 'center' }}
                  >
                    Install MetaMask
                  </a>
                )}
                <motion.button
                  className="btn btn-secondary btn-full"
                  whileHover={{ scale: 1.01 }} whileTap={{ scale: 0.98 }}
                  onClick={reset}
                >
                  Try Again
                </motion.button>
              </motion.div>
            )}
          </AnimatePresence>
        </motion.div>
      </section>
    </div>
  );
}
