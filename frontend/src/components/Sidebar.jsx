import { useNavigate, useLocation } from 'react-router-dom';
import {
  LayoutDashboard,
  UploadCloud,
  ShieldCheck,
  Folder,
  Activity,
  User,
  LogOut,
  RotateCcw,
  Layers,
} from 'lucide-react';

const NAV_GROUPS = [
  {
    group: 'Operational',
    items: [
      { path: '/dashboard',      label: 'Dashboard',      icon: LayoutDashboard },
      { path: '/upload',         label: 'Upload File',    icon: UploadCloud },
      { path: '/my-files',       label: 'My Files',       icon: Folder },
    ]
  },
  {
    group: 'Forensics',
    items: [
      { path: '/verify',         label: 'Verify Integrity', icon: ShieldCheck },
      { path: '/recovery',       label: 'Recovery Hub',    icon: RotateCcw },
      { path: '/batch',          label: 'Batch Registration', icon: Layers },
    ]
  },
  {
    group: 'Ledger',
    items: [
      { path: '/blockchain-log', label: 'Blockchain Log', icon: Activity },
    ]
  },
  {
    group: 'Account',
    items: [
      { path: '/profile',        label: 'Profile', icon: User },
    ]
  }
];

function BrandMark({ size = 36 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 40 40" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true" style={{ flexShrink: 0 }}>
      <defs>
        <linearGradient id="dpShield" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#C6F05A" />
          <stop offset="100%" stopColor="#8FB82A" />
        </linearGradient>
      </defs>
      <path d="M20 3.5L33 8.5V18.5C33 26.5 27.6 32.8 20 36.5C12.4 32.8 7 26.5 7 18.5V8.5L20 3.5Z" fill="url(#dpShield)" fillOpacity="0.16" stroke="#B5F23D" strokeWidth="1.4"/>
      <path d="M14 14.5H22.2L26 18.2V28.5H14V14.5Z" fill="#101010" stroke="#B5F23D" strokeWidth="1.2" strokeLinejoin="round"/>
      <path d="M22.2 14.5V18.2H26" stroke="#B5F23D" strokeWidth="1.2" strokeLinejoin="round"/>
      <path d="M17 22.2L19.2 24.4L23.2 20.2" stroke="#B5F23D" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"/>
    </svg>
  );
}

export default function Sidebar({ onLogout }) {
  const navigate = useNavigate();
  const { pathname } = useLocation();

  const isActive = (path) =>
    pathname === path || (path !== '/dashboard' && pathname.startsWith(path));

  return (
    <aside className="sidebar">
      {/* Logo Area */}
      <div className="logo-area">
        <div className="brand-mark-wrap">
          <BrandMark size={38} />
        </div>
        <div className="brand-text">
          <div className="logo-name">DataProof</div>
          <div className="logo-sub">Digital Forensics</div>
        </div>
      </div>

      {/* Navigation */}
      <nav className="nav" style={{ padding: '16px 12px', gap: 20, display: 'flex', flexDirection: 'column', overflowY: 'auto' }}>
        {NAV_GROUPS.map(group => (
          <div key={group.group} style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <div style={{ 
              fontSize: 10, 
              fontWeight: 800, 
              color: 'var(--text-muted)', 
              textTransform: 'uppercase', 
              letterSpacing: '0.1em',
              paddingLeft: 14,
              marginBottom: 4,
              opacity: 0.75
            }}>
              {group.group}
            </div>
            {group.items.map(n => {
              const Icon = n.icon;
              const active = isActive(n.path);
              return (
                <button
                  key={n.path}
                  className={`nav-btn${active ? ' active' : ''}`}
                  onClick={() => navigate(n.path)}
                  style={{
                    borderRadius: '10px',
                    padding: '10px 14px',
                    fontSize: 13,
                    fontWeight: active ? 700 : 500,
                    color: active ? 'var(--lime)' : 'var(--text-secondary)',
                    background: active ? 'rgba(181, 242, 61, 0.08)' : 'transparent',
                    transition: 'all 0.2s ease',
                    display: 'flex', alignItems: 'center', border: 'none', cursor: 'pointer', width: '100%', textAlign: 'left',
                    position: 'relative'
                  }}
                >
                  {active && (
                    <div style={{ 
                      position: 'absolute', 
                      left: 0, 
                      top: '20%', 
                      bottom: '20%', 
                      width: 3, 
                      background: 'var(--lime)', 
                      borderRadius: '0 4px 4px 0',
                      boxShadow: '0 0 12px rgba(181,242,61,0.35)'
                    }} />
                  )}
                  <Icon size={18} className="nav-icon" style={{ 
                    marginRight: 12, 
                    color: active ? 'var(--lime)' : 'var(--text-muted)',
                    opacity: active ? 1 : 0.75
                  }} />
                  {n.label}
                </button>
              );
            })}
          </div>
        ))}
      </nav>

      {/* Footer / Connection State */}
      <div className="sidebar-foot" style={{ padding: '16px 16px 18px', borderTop: '1px solid var(--border)' }}>
        <div style={{ 
          display: 'flex', alignItems: 'center', gap: 8, 
          padding: '9px 12px', background: 'rgba(181, 242, 61, 0.06)', 
          border: '1px solid rgba(181, 242, 61, 0.16)', borderRadius: '8px',
          fontSize: 10, fontWeight: 700, color: 'var(--lime)',
          marginBottom: 12
        }}>
          <div style={{ width: 6, height: 6, borderRadius: '50%', background: 'var(--lime)', animation: 'pulse 2s infinite', flexShrink: 0 }}></div>
          <span style={{ lineHeight: 1.3 }}>Network Secure · Sepolia</span>
        </div>
        
        {onLogout && (
          <button
            className="logout-btn"
            onClick={onLogout}
            style={{
              width: '100%',
              display: 'flex', alignItems: 'center', gap: 10,
              padding: '10px 4px', borderRadius: '8px',
              color: 'var(--text-muted)', fontSize: 12, fontWeight: 600,
              background: 'transparent', border: 'none', cursor: 'pointer',
              transition: 'all 0.2s ease'
            }}
          >
            <LogOut size={14} />
            <span>Terminate Session</span>
          </button>
        )}
      </div>
    </aside>
  );
}
