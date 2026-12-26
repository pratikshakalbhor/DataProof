import React from 'react';
import '@testing-library/jest-dom';
import { render, screen, waitFor } from '@testing-library/react';

const mockV2Contract = {
  target: '0x1234567890123456789012345678901234567890',
  runner: { getAddress: jest.fn(), provider: { getCode: jest.fn() } },
  isApprovedIssuer: jest.fn(),
  computeProofId: jest.fn(),
  verifyProof: jest.fn(),
  registerPersonalDocument: jest.fn(),
  issueInstitutionalCertificate: jest.fn(),
};
mockV2Contract.registerPersonalDocument.estimateGas = jest.fn();
mockV2Contract.issueInstitutionalCertificate.estimateGas = jest.fn();

const mockProvider = {
  getSigner: jest.fn(),
  getCode: jest.fn(),
};

jest.mock('ethers', () => ({
  ethers: {
    BrowserProvider: jest.fn(),
    Contract: jest.fn(),
  },
  keccak256: jest.fn(() => '0x' + 'a'.repeat(64)),
  AbiCoder: { defaultAbiCoder: () => ({ encode: () => '0x' }) },
  concat: jest.fn(() => '0x'),
}));

jest.mock('./utils/merkle', () => ({
  sha256File: jest.fn(async () => 'a'.repeat(64)),
}));

jest.mock('./utils/api', () => ({
  uploadFile: jest.fn(),
  sealTransaction: jest.fn(async () => ({ success: true })),
  confirmTransaction: jest.fn(async () => ({ success: true, chainStatus: 'VERIFIED' })),
  updateFileTxStatus: jest.fn(async () => ({ success: true })),
  getAllFiles: jest.fn(async () => ({ files: [] })),
  verifyFile: jest.fn(),
  verifyByHash: jest.fn(),
  apiClient: { get: jest.fn(), post: jest.fn() },
}));

import { ethers } from 'ethers';
import {
  registerDocumentV2OnBlockchain,
  resolveVerificationLabel,
  BLOCKCHAIN_ERROR,
  VERIFICATION_STATE,
} from './utils/blockchain';
import Upload from './pages/Upload';

const WALLET_A = '0x1111111111111111111111111111111111111111';
const WALLET_B = '0x2222222222222222222222222222222222222222';
const ISSUER_WALLET = '0x3333333333333333333333333333333333333333';

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  process.env.REACT_APP_CHAIN_ID = '11155111';
  process.env.REACT_APP_CRYPTO_VAULT_ADDRESS = '0xB2882DB1A3eDe3342D277A6E3399afDE83150075';
  process.env.REACT_APP_REGISTRY_V2_ADDRESS = '0x1234567890123456789012345678901234567890';

  ethers.BrowserProvider.mockImplementation(() => mockProvider);
  ethers.Contract.mockImplementation(() => mockV2Contract);

  window.ethereum = {
    request: jest.fn(async ({ method }) => {
      if (method === 'eth_chainId') return '0xaa36a7';
      if (method === 'eth_requestAccounts') return [WALLET_A];
      return null;
    }),
  };

  mockProvider.getSigner.mockResolvedValue({
    getAddress: jest.fn(async () => WALLET_A),
    provider: mockProvider,
  });
  mockV2Contract.runner.getAddress.mockResolvedValue(WALLET_A);
  mockV2Contract.isApprovedIssuer.mockResolvedValue(false);
  mockV2Contract.computeProofId.mockResolvedValue('0x' + 'c'.repeat(64));
  mockV2Contract.verifyProof.mockResolvedValue([false]);
  mockV2Contract.registerPersonalDocument.estimateGas.mockResolvedValue(500000n);
  mockV2Contract.issueInstitutionalCertificate.estimateGas.mockResolvedValue(600000n);
});

describe('Phase 2 V2 Hybrid Registration Integration Tests', () => {
  test('1. Two independent ordinary wallets can self-register without admin authorization', async () => {
    const hash = 'a'.repeat(64);
    const txHashA = '0x' + '1'.repeat(64);
    const txHashB = '0x' + '2'.repeat(64);

    mockV2Contract.registerPersonalDocument.mockResolvedValueOnce({
      hash: txHashA,
      wait: async () => ({ hash: txHashA, blockNumber: 10, status: 1 }),
    });
    mockV2Contract.verifyProof
      .mockResolvedValueOnce([false])
      .mockResolvedValueOnce([true, '0x' + hash, WALLET_A, '0x0000000000000000000000000000000000000000', 0, false, true, 1700000000n]);

    const resA = await registerDocumentV2OnBlockchain({
      fileId: 'FILE-WA-1',
      fileHash: hash,
      fileSize: 100,
      registrationMode: 'personal',
    });
    expect(resA.success).toBe(true);
    expect(resA.registrationMode).toBe('personal');
    expect(resA.isIssuerCert).toBe(false);

    mockV2Contract.runner.getAddress.mockResolvedValue(WALLET_B);
    mockV2Contract.registerPersonalDocument.mockResolvedValueOnce({
      hash: txHashB,
      wait: async () => ({ hash: txHashB, blockNumber: 11, status: 1 }),
    });
    mockV2Contract.verifyProof
      .mockResolvedValueOnce([false])
      .mockResolvedValueOnce([true, '0x' + hash, WALLET_B, '0x0000000000000000000000000000000000000000', 0, false, true, 1700000001n]);

    const resB = await registerDocumentV2OnBlockchain({
      fileId: 'FILE-WB-1',
      fileHash: hash,
      fileSize: 100,
      registrationMode: 'personal',
    });
    expect(resB.success).toBe(true);
    expect(resB.owner).toBe(WALLET_B);
  });

  test('2. Unauthorized wallet cannot issue institutional certificate', async () => {
    mockV2Contract.isApprovedIssuer.mockResolvedValue(false);
    await expect(
      registerDocumentV2OnBlockchain({
        fileId: 'FILE-UNAUTH',
        fileHash: 'a'.repeat(64),
        fileSize: 100,
        registrationMode: 'institutional',
      })
    ).rejects.toMatchObject({ code: BLOCKCHAIN_ERROR.UNAUTHORIZED_WALLET });
  });

  test('3. Approved institutional issuer can issue certificate', async () => {
    mockV2Contract.runner.getAddress.mockResolvedValue(ISSUER_WALLET);
    mockV2Contract.isApprovedIssuer.mockResolvedValue(true);
    const txHash = '0x' + '3'.repeat(64);
    mockV2Contract.issueInstitutionalCertificate.mockResolvedValue({
      hash: txHash,
      wait: async () => ({ hash: txHash, blockNumber: 20, status: 1 }),
    });
    mockV2Contract.verifyProof
      .mockResolvedValueOnce([false])
      .mockResolvedValueOnce([true, '0x' + 'a'.repeat(64), ISSUER_WALLET, ISSUER_WALLET, 1, false, true, 1700000002n]);

    const res = await registerDocumentV2OnBlockchain({
      fileId: 'FILE-INST-1',
      fileHash: 'a'.repeat(64),
      fileSize: 200,
      registrationMode: 'institutional',
      recipientAddress: WALLET_A,
      certificateId: 'CERT-100',
    });
    expect(res.success).toBe(true);
    expect(res.registrationMode).toBe('institutional');
    expect(res.isIssuerCert).toBe(true);
  });

  test('4. Duplicate registration per wallet and mode is rejected', async () => {
    mockV2Contract.verifyProof.mockResolvedValue([true]);
    await expect(
      registerDocumentV2OnBlockchain({
        fileId: 'FILE-DUP',
        fileHash: 'a'.repeat(64),
        fileSize: 100,
        registrationMode: 'personal',
      })
    ).rejects.toMatchObject({ code: BLOCKCHAIN_ERROR.ALREADY_SEALED });
  });

  test('5. Failed MetaMask transaction (status 0) rejects with TX_FAILED', async () => {
    const txHash = '0x' + '4'.repeat(64);
    mockV2Contract.registerPersonalDocument.mockResolvedValue({
      hash: txHash,
      wait: async () => ({ hash: txHash, blockNumber: 21, status: 0 }),
    });
    await expect(
      registerDocumentV2OnBlockchain({
        fileId: 'FILE-FAIL',
        fileHash: 'a'.repeat(64),
        fileSize: 100,
        registrationMode: 'personal',
      })
    ).rejects.toMatchObject({ code: BLOCKCHAIN_ERROR.TX_FAILED });
  });

  test('6. Verification labels strictly distinguish Self-Registered vs Institution Verified and V2 states', () => {
    expect(resolveVerificationLabel(VERIFICATION_STATE.VERIFIED, 'personal', false)).toBe('Self-Registered');
    expect(resolveVerificationLabel(VERIFICATION_STATE.VERIFIED, 'institutional', true)).toBe('Institution Verified');
    expect(resolveVerificationLabel(VERIFICATION_STATE.HASH_MISMATCH)).toBe('Modified Document');
    expect(resolveVerificationLabel(VERIFICATION_STATE.REVOKED)).toBe('Revoked');
    expect(resolveVerificationLabel(VERIFICATION_STATE.ISSUER_INACTIVE)).toBe('Issuer Inactive');
    expect(resolveVerificationLabel(VERIFICATION_STATE.NOT_REGISTERED)).toBe('Not Registered');
    expect(resolveVerificationLabel(VERIFICATION_STATE.NETWORK_UNAVAILABLE)).toBe('Verification Unavailable');
  });

  test('7. Upload UI hides Institutional Certificate Issuance from non-approved wallets', async () => {
    mockV2Contract.isApprovedIssuer.mockResolvedValue(false);
    const { container } = render(<Upload walletAddress={WALLET_A} onNavigate={jest.fn()} onRefresh={jest.fn()} />);
    const input = container.querySelector('input[type="file"]');
    const file = new File(['doc'], 'personal.txt', { type: 'text/plain' });
    const { fireEvent } = require('@testing-library/react');
    fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => expect(screen.getByText(/Personal Document Registration/i)).toBeInTheDocument());
    expect(screen.queryByText(/Institutional Certificate Issuance/i)).not.toBeInTheDocument();
  });

  test('8. Upload UI shows Institutional Certificate Issuance to approved issuers', async () => {
    mockV2Contract.isApprovedIssuer.mockResolvedValue(true);
    const { container } = render(<Upload walletAddress={ISSUER_WALLET} onNavigate={jest.fn()} onRefresh={jest.fn()} />);
    const input = container.querySelector('input[type="file"]');
    const file = new File(['cert'], 'cert.pdf', { type: 'application/pdf' });
    const { fireEvent } = require('@testing-library/react');
    fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => expect(screen.getByText(/Institutional Certificate Issuance/i)).toBeInTheDocument());
  });
});
