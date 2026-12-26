import React from 'react';
import { ExternalLink, ShieldCheck, ShieldAlert, Clock, AlertTriangle, HelpCircle, Link2 } from 'lucide-react';
import { getTxUrl, getAddressUrl, resolveVerificationLabel, getNetworkConfig, getContractConfig } from '../utils/blockchain';

const STATE_STYLES = {
  VERIFIED:            { color: 'var(--accent-teal)',   bg: 'rgba(127, 217, 122, 0.1)',  border: 'rgba(127, 217, 122, 0.28)',  icon: ShieldCheck },
  HASH_MISMATCH:       { color: 'var(--accent-red)',    bg: 'rgba(240, 106, 106, 0.1)',  border: 'rgba(240, 106, 106, 0.28)',  icon: ShieldAlert },
  TAMPERED:            { color: 'var(--accent-red)',    bg: 'rgba(240, 106, 106, 0.1)',  border: 'rgba(240, 106, 106, 0.28)',  icon: ShieldAlert },
  NOT_REGISTERED:      { color: 'var(--accent-orange)', bg: 'rgba(242, 180, 92, 0.1)', border: 'rgba(242, 180, 92, 0.28)', icon: HelpCircle },
    PENDING:             { color: 'var(--accent-primary, var(--lime))',   bg: 'rgba(181, 242, 61, 0.08)',  border: 'rgba(181, 242, 61, 0.25)',  icon: Clock },
  NETWORK_UNAVAILABLE: { color: '#F6C57A',              bg: 'rgba(242, 180, 92, 0.1)',  border: 'rgba(242, 180, 92, 0.28)',  icon: AlertTriangle },
  REGISTRATION_FAILED: { color: 'var(--accent-red)',    bg: 'rgba(240, 106, 106, 0.1)',  border: 'rgba(240, 106, 106, 0.28)',  icon: AlertTriangle },
  REVOKED:             { color: 'var(--accent-red)',    bg: 'rgba(240, 106, 106, 0.1)',  border: 'rgba(240, 106, 106, 0.28)',  icon: ShieldAlert },
  ISSUER_INACTIVE:     { color: 'var(--accent-orange)', bg: 'rgba(242, 180, 92, 0.1)', border: 'rgba(242, 180, 92, 0.28)', icon: AlertTriangle },
};

export default function BlockchainProofCard({
  state = 'VERIFIED',
  registrationMode = '',
  isIssuerCert = false,
  originalHash,
  blockchainHash,
  txHash,
  blockNumber,
  timestamp,
  uploaderWallet,
  contractAddress,
  network,
  chainId,
  title = 'Blockchain Proof',
}) {
  const net = getNetworkConfig();
  const contracts = getContractConfig();
  const resolvedContract = contractAddress || contracts.cryptoVaultAddress || '';
  const resolvedNetwork = network || net.name;
  const resolvedChainId = chainId || net.chainIdDecimal;

  const explorerTxUrl = getTxUrl(txHash, resolvedChainId);
  const explorerContractUrl = getAddressUrl(resolvedContract, resolvedChainId);
  const style = STATE_STYLES[state] || STATE_STYLES.NOT_REGISTERED;
  const Icon = style.icon;
  const label = resolveVerificationLabel(state, registrationMode, isIssuerCert);

  const formattedTs = timestamp
    ? (typeof timestamp === 'number'
        ? new Date(timestamp * 1000).toLocaleString()
        : new Date(timestamp).toLocaleString())
    : '—';

  const rows = [
    { label: 'Original File Hash',         value: originalHash || '—', mono: true },
    { label: 'Blockchain Registered Hash', value: blockchainHash || '—', mono: true },
    { label: 'Transaction Hash',           value: txHash && txHash !== 'pending' ? txHash : '—', mono: true },
    { label: 'Block Number',               value: blockNumber && Number(blockNumber) > 0 ? `#${blockNumber}` : '—', mono: true },
    { label: 'Registration Timestamp',     value: formattedTs, mono: false },
    { label: 'Uploader Wallet',            value: uploaderWallet || '—', mono: true },
    { label: 'Contract Address',           value: resolvedContract || '—', mono: true },
    { label: 'Network',                    value: resolvedNetwork, mono: false },
  ];

  return (
    <div style={{
      background: 'var(--bg-card)',
      border: `1px solid ${style.border}`,
      borderRadius: 14,
      padding: '20px',
    }}>
      <div style={{
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 12,
        marginBottom: 16,
        flexWrap: 'wrap',
      }}>
        <div style={{
          display: 'flex',
          alignItems: 'center',
          gap: 8,
          fontSize: 12,
          fontWeight: 800,
          textTransform: 'uppercase',
          letterSpacing: '0.08em',
          color: 'var(--text-primary)',
        }}>
          <Link2 size={14} color={style.color} />
          {title}
        </div>

        <span style={{
          display: 'inline-flex',
          alignItems: 'center',
          gap: 6,
          padding: '4px 10px',
          borderRadius: 20,
          fontSize: 11,
          fontWeight: 700,
          color: style.color,
          background: style.bg,
          border: `1px solid ${style.border}`,
        }}>
          <Icon size={12} />
          {label}
        </span>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))', gap: 12 }}>
        {rows.map((row) => (
          <div key={row.label} style={{
            padding: '10px 12px',
            borderRadius: 8,
            background: 'var(--bg-elevated, #141414)',
            border: '1px solid var(--border-color, #343B34)',
          }}>
            <div style={{
              fontSize: 10,
              color: 'var(--text-muted)',
              textTransform: 'uppercase',
              letterSpacing: '0.06em',
              marginBottom: 4,
            }}>
              {row.label}
            </div>
            <div style={{
              fontSize: 11,
              fontFamily: row.mono ? 'var(--font-mono)' : 'inherit',
              color: 'var(--text-primary)',
              wordBreak: 'break-all',
            }}>
              {row.value}
            </div>
          </div>
        ))}
      </div>

      <div style={{
        display: 'flex',
        alignItems: 'center',
        gap: 16,
        marginTop: 14,
        flexWrap: 'wrap',
      }}>
        {explorerTxUrl ? (
          <a
            href={explorerTxUrl}
            target="_blank"
            rel="noreferrer"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              fontSize: 12,
              fontWeight: 600,
              color: 'var(--accent-teal)',
              textDecoration: 'none',
            }}
          >
            View Transaction on Explorer <ExternalLink size={12} />
          </a>
        ) : (
          <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
            {Number(resolvedChainId) === 31337
              ? 'Local Hardhat network (no public block explorer)'
              : 'Explorer link unavailable until transaction is submitted'}
          </span>
        )}

        {explorerContractUrl && (
          <a
            href={explorerContractUrl}
            target="_blank"
            rel="noreferrer"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              fontSize: 12,
              fontWeight: 600,
              color: 'var(--accent-primary, var(--lime))',
              textDecoration: 'none',
            }}
          >
            View Contract on Explorer <ExternalLink size={12} />
          </a>
        )}
      </div>
    </div>
  );
}
