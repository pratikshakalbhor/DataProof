import React, { useState, useEffect } from 'react';
import { Routes, Route, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { Toaster } from 'react-hot-toast';
import './index.css';

// Pages
import Login from './pages/Login';
import Dashboard from './pages/Dashboard';
import Upload from './pages/Upload';
import Verify from './pages/Verify';
import PrivateVerify from './pages/PrivateVerify';
import MyFiles from './pages/MyFiles';
import BlockchainLog from './pages/BlockchainLog';
import FileDetails from './pages/FileDetails';
import Profile from './pages/Profile';
import PublicVerify from './pages/PublicVerify';
import RecoveryHub from './pages/RecoveryHub';
import BatchRegistration from './pages/BatchRegistration';

// Components
import Sidebar from './components/Sidebar';
import Topbar from './components/Topbar';

import {
  clearSession,
  logoutAPI,
} from './utils/api';
import { validateStartupConfig, validateBackendNetworkSync } from './utils/blockchain';
import toast from 'react-hot-toast';

const RefreshContext = React.createContext({ refreshKey: 0, triggerRefresh: () => {} });
const useRefreshContext = () => React.useContext(RefreshContext);

const TITLES = {
  '/dashboard': 'Dashboard',
  '/upload': 'Upload File',
  '/my-files': 'My Files',
  '/verify': 'Verify Integrity',
  '/recovery': 'Recovery Hub',
  '/blockchain-log': 'Blockchain Log',
  '/profile': 'Profile',
};

function usePageTitle() {
  const { pathname } = useLocation();
  if (pathname.startsWith('/files/')) return 'Asset Details';
  return TITLES[pathname] || 'Forensic System';
}

function AppLayout({ walletAddress, onLogout }) {
  const title = usePageTitle();
  const navigate = useNavigate();
  const [mobileOpen, setMobileOpen] = useState(false);
  const { refreshKey, triggerRefresh } = useRefreshContext();

  return (
    <div className={`app-container${mobileOpen ? ' mobile-sidebar-open' : ''}`}>
      <Sidebar onLogout={onLogout} mobileOpen={mobileOpen} setMobileOpen={setMobileOpen} />
      <div className="main-layout" onClick={() => mobileOpen && setMobileOpen(false)}>
        <Topbar 
          walletAddress={walletAddress} 
          pageTitle={title} 
          onDisconnect={onLogout} 
          onMenuClick={() => setMobileOpen(!mobileOpen)}
        />
        <main className="content-area">
          <div className="page">
            <Routes>
              <Route path="/" element={<Navigate to="/dashboard" replace />} />
              <Route path="/dashboard" element={<Dashboard walletAddress={walletAddress} refreshKey={refreshKey} />} />
              <Route path="/upload" element={<Upload walletAddress={walletAddress} onNavigate={(path) => {
                if (path === 'files') navigate('/my-files');
                else navigate(path);
              }} onRefresh={triggerRefresh} />} />
              <Route path="/verify" element={<Verify walletAddress={walletAddress} onNotify={() => {}} onRefresh={triggerRefresh} />} />
<Route path="/private-verify" element={<PrivateVerify walletAddress={walletAddress} onNotify={() => {}} />} />
              <Route path="/my-files" element={<MyFiles walletAddress={walletAddress} refreshKey={refreshKey} onRefresh={triggerRefresh} />} />
              <Route path="/archive" element={<Navigate to="/dashboard" replace />} />
              <Route path="/blockchain-log" element={<BlockchainLog walletAddress={walletAddress} />} />
              <Route path="/files/:id" element={<FileDetails walletAddress={walletAddress} />} />
              <Route path="/profile" element={<Profile walletAddress={walletAddress} onLogout={onLogout} />} />
              {RecoveryHub ? <Route path="/recovery" element={<RecoveryHub walletAddress={walletAddress} onNotify={() => {}} />} /> : null}
<Route path="/batch" element={<BatchRegistration walletAddress={walletAddress} onNotify={() => {}} />} />
              <Route path="*" element={<Navigate to="/dashboard" replace />} />
            </Routes>
          </div>
        </main>
      </div>
    </div>
  );
}

export default function App() {
const [walletAddress, setWalletAddress] = useState(null);
const [loading, setLoading] = useState(true);
  const [refreshKey, setRefreshKey] = useState(0);
  const location = useLocation();

  const triggerRefresh = () => setRefreshKey(prev => prev + 1);

const isPublicRoute = location.pathname.startsWith('/verify-public/');

  // ── Helper: logout ──
  const handleLogout = async () => {
    const t = localStorage.getItem('dp_token');
    if (t) {
      try {
        await logoutAPI(t);
      } catch (e) {
        // Ignore logout errors
      }
    }
    clearSession();
    setWalletAddress(null);
  };

  // ── Handle session expired from API interceptor ──
  useEffect(() => {
    const handleSessionExpired = () => {
      clearSession();
      setWalletAddress(null);
    };

    window.addEventListener('dp:session-expired', handleSessionExpired);
    return () => {
      window.removeEventListener('dp:session-expired', handleSessionExpired);
    };
  }, []);

  useEffect(() => {
    // Check for existing session on startup
    const savedToken = localStorage.getItem('dp_token');
    const savedAddress = localStorage.getItem('dp_address');
    const savedExpiresAt = localStorage.getItem('dp_expiresAt');

    if (savedToken && savedAddress && savedExpiresAt) {
      const expiresAt = new Date(savedExpiresAt);
      if (expiresAt > new Date()) {
        setWalletAddress(savedAddress);
      } else {
        // Session expired
        clearSession();
      }
    }
    setLoading(false);

    // Validate startup blockchain config & backend network sync
    const cfgCheck = validateStartupConfig();
    if (!cfgCheck.valid) {
      console.error('[startup] Blockchain config error:', cfgCheck.issues.join('; '));
      toast.error(cfgCheck.issues[0], { duration: 6000 });
    } else {
      validateBackendNetworkSync().then((sync) => {
        if (!sync.synced && sync.reason) {
          console.error('[startup] Backend network mismatch:', sync.reason);
          toast.error(sync.reason, { duration: 8000 });
        }
      });
    }

    if (window.ethereum) {
      const handleAccounts = (accs) => {
        if (accs.length === 0) {
          clearSession();
          setWalletAddress(null);
        } else {
          setWalletAddress(accs[0]);
          localStorage.setItem('walletAddress', accs[0]);
        }
      };

      window.ethereum.on('accountsChanged', handleAccounts);

      return () => {
        if (window.ethereum.removeListener) {
          window.ethereum.removeListener('accountsChanged', handleAccounts);
        }
      };
    }
  }, []);

  const handleConnected = (addr) => {
    setWalletAddress(addr);
    localStorage.setItem('walletAddress', addr);
  };

  if (loading) {
    return (
      <div className="loading-screen" style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', background: '#181818', color: '#9CA39B', fontFamily: 'DM Sans, sans-serif' }}>
        <div style={{ textAlign: 'center' }}>
          <div className="spin-ring" style={{ margin: '0 auto 16px' }} />
          <div style={{ fontSize: 13, letterSpacing: '0.08em', textTransform: 'uppercase' }}>Initializing Forensic Vault</div>
        </div>
      </div>
    );
  }

  return (
    <>
      <Toaster position="top-right" toastOptions={{
        style: { background: '#101010', color: '#F4F4F0', border: '1px solid #343B34' }
      }} />
      
      {isPublicRoute ? (
        <Routes>
          <Route path="/verify-public/:fileId" element={<PublicVerify />} />
        </Routes>
      ) : !walletAddress ? (
        <Login onConnected={handleConnected} />
      ) : (
        <RefreshContext.Provider value={{ refreshKey, triggerRefresh }}>
          <AppLayout walletAddress={walletAddress} onLogout={handleLogout} />
        </RefreshContext.Provider>
      )}
    </>
  );
}