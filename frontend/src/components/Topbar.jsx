import { useState, useRef, useEffect } from 'react';
import { Settings, ExternalLink, ShieldCheck, Cpu, LogOut, Copy, Check, Menu } from 'lucide-react';
import NotificationDropdown from './NotificationDropdown';

function BrandMark({ size = 28 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 40 40" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true" style={{ flexShrink: 0, display: 'block' }}>
      <defs>
        <linearGradient id="dpShieldTop" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#C6F05A" />
          <stop offset="100%" stopColor="#8FB82A" />
        </linearGradient>
      </defs>
      <path d="M20 3.5L33 8.5V18.5C33 26.5 27.6 32.8 20 36.5C12.4 32.8 7 26.5 7 18.5V8.5L20 3.5Z" fill="url(#dpShieldTop)" fillOpacity="0.16" stroke="#B5F23D" strokeWidth="1.4"/>
      <path d="M14 14.5H22.2L26 18.2V28.5H14V14.5Z" fill="#101010" stroke="#B5F23D" strokeWidth="1.2" strokeLinejoin="round"/>
      <path d="M22.2 14.5V18.2H26" stroke="#B5F23D" strokeWidth="1.2" strokeLinejoin="round"/>
      <path d="M17 22.2L19.2 24.4L23.2 20.2" stroke="#B5F23D" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"/>
    </svg>
  );
}

export default function Topbar({ pageTitle, walletAddress, onDisconnect, onMenuClick }) {
  const [showSettings, setShowSettings] = useState(false);
  const [copied, setCopied] = useState(false);
  const settingsRef = useRef(null);

  // Close settings on outside click
  useEffect(() => {
    const handler = e => {
      if (settingsRef.current && !settingsRef.current.contains(e.target)) {
        setShowSettings(false);
      }
    };
    document.addEventListener('mousedown', handler);
    return () => document.removeEventListener('mousedown', handler);
  }, []);

  const copyAddress = () => {
    navigator.clipboard.writeText(walletAddress);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };


  return (
    <header className="topbar">
      {/* Mobile Toggle */}
      <button 
        className="mobile-menu-btn"
        onClick={onMenuClick}
        aria-label="Open menu"
        style={{
          background: 'transparent', border: 'none', color: 'var(--text-secondary)',
          display: 'none', alignItems: 'center', justifyContent: 'center',
          cursor: 'pointer', padding: 4, marginRight: 4, flexShrink: 0
        }}
      >
        <Menu size={20} />
      </button>

      {/* Left — Brand + page context */}
      <div className="topbar-left">
        <div className="topbar-brand">
          <div className="topbar-brand-mark">
            <BrandMark size={30} />
          </div>
          <div className="topbar-brand-name">DataProof</div>
        </div>

        <div className="topbar-divider topbar-divider-brand" aria-hidden="true" />

        <div className="topbar-page-meta">
          <div className="topbar-page-title">
            {pageTitle}
          </div>
          <div className="topbar-page-subtitle">
            Forensic Node
          </div>
        </div>
      </div>

      {/* Right Actions */}
      <div className="topbar-right">
        
        {/* Network Badge */}
        <div className="sim-badge topbar-network-badge">
          <span className="topbar-network-dot" />
          <span className="topbar-network-label">Sepolia Testnet</span>
          <span className="topbar-network-label-short">Sepolia</span>
        </div>

        {/* Notifications */}
        <NotificationDropdown walletAddress={walletAddress} />

        {/* Settings Gear */}
        <div style={{ position: 'relative', flexShrink: 0 }} ref={settingsRef}>
          <button
            onClick={() => setShowSettings(!showSettings)}
            aria-label="Settings"
            style={{
              width: 36, height: 36, borderRadius: 'var(--r-md)',
              border: '1px solid var(--border)',
              background: showSettings ? 'rgba(181,242,61,0.08)' : '#141414',
              color: showSettings ? 'var(--lime)' : 'var(--text-secondary)',
              cursor: 'pointer', display: 'flex', alignItems: 'center', justifyContent: 'center',
              transition: 'all 0.2s', flexShrink: 0
            }}
          >
            <Settings size={18} />
          </button>

          {/* Settings Dropdown */}
          {showSettings && (
            <div style={{
              position: 'absolute', top: 'calc(100% + 12px)', right: 0,
              width: 300, maxWidth: 'calc(100vw - 24px)', background: 'var(--bg-card)', border: '1px solid var(--border)',
              borderRadius: '16px', boxShadow: '0 20px 50px rgba(0,0,0,0.5)',
              zIndex: 1000, overflow: 'hidden',
              animation: 'slideInDown 0.2s ease-out'
            }}>
              <div style={{ padding: '16px 20px', borderBottom: '1px solid var(--border)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontSize: 13, fontWeight: 800, color: 'var(--text-primary)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>Identity Panel</span>
                <span style={{ fontSize: 10, color: 'var(--lime)', fontWeight: 700 }}>VERIFIED</span>
              </div>

              {/* Wallet Section */}
              <div style={{ padding: '16px', borderBottom: '1px solid var(--border)' }}>
                <div style={{ fontSize: 11, color: 'var(--text-muted)', marginBottom: 6, textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                  Connected Wallet
                </div>
                <div style={{ fontSize: 12, fontFamily: 'var(--font-mono)', color: 'var(--text-primary)', wordBreak: 'break-all', marginBottom: 10 }}>
                  {walletAddress}
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <button onClick={copyAddress} style={{ 
                    flex: 1, padding: '6px', borderRadius: 6, border: '1px solid var(--border)', 
                    background: '#141414', color: 'var(--text-primary)', 
                    fontSize: 11, cursor: 'pointer', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6 
                  }}>
                    {copied ? <Check size={12} color="var(--lime)" /> : <Copy size={12} />}
                    {copied ? 'Copied!' : 'Copy Address'}
                  </button>
                  <a href={`https://sepolia.etherscan.io/address/${walletAddress}`} target="_blank" rel="noreferrer" style={{ 
                    flex: 1, padding: '6px', borderRadius: 6, border: '1px solid var(--border)', 
                    background: '#141414', color: 'var(--text-primary)', 
                    fontSize: 11, textDecoration: 'none', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6 
                  }}>
                    <ExternalLink size={12} />
                    Explorer
                  </a>
                </div>
              </div>

              {/* Security Section */}
              <div style={{ padding: '16px', borderBottom: '1px solid var(--border)' }}>
                <div style={{ fontSize: 11, color: 'var(--text-muted)', marginBottom: 10, textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                  Security Layers
                </div>
                {[
                  { label: 'AES-256 Encryption', icon: ShieldCheck },
                  { label: 'SHA-256 Hashing', icon: Cpu },
                  { label: 'Blockchain Seal', icon: ExternalLink }
                ].map((item, i) => (
                  <div key={i} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8, fontSize: 11 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, color: 'var(--text-secondary)' }}>
                      <item.icon size={12} />
                      {item.label}
                    </div>
                    <span style={{ color: '#8BE08A', fontWeight: 600 }}>Active</span>
                  </div>
                ))}
              </div>

              {/* Actions Section */}
              <div style={{ padding: '12px' }}>
                <button
                  onClick={() => { setShowSettings(false); onDisconnect(); }}
                  style={{
                    width: '100%', padding: '10px', borderRadius: 8,
                    background: 'rgba(240,106,106,0.08)', border: '1px solid rgba(240,106,106,0.2)',
                    color: '#FF8A8A', fontSize: 12, fontWeight: 700, cursor: 'pointer',
                    display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 8,
                    transition: 'all 0.2s'
                  }}
                  onMouseEnter={e => e.currentTarget.style.background = 'rgba(240,106,106,0.14)'}
                  onMouseLeave={e => e.currentTarget.style.background = 'rgba(240,106,106,0.08)'}
                >
                  <LogOut size={14} />
                  Disconnect Wallet
                </button>
              </div>
            </div>
          )}
        </div>

      </div>
    </header>
  );
}
