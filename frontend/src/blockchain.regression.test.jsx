import React from 'react';
import '@testing-library/jest-dom';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';

jest.mock('react-router-dom', () => ({
  useNavigate: () => jest.fn(),
  MemoryRouter: ({ children }) => <div>{children}</div>,
}), { virtual: true });
const { MemoryRouter } = require('react-router-dom');

// Mock ethers before importing blockchain.js
const mockContractInstance = {
  target: '0xB2882DB1A3eDe3342D277A6E3399afDE83150075',
  runner: {
    getAddress: jest.fn(),
    provider: {
      getCode: jest.fn(),
    },
  },
  getOwner: jest.fn(),
  owner: jest.fn(),
  isAuthorizedUploader: jest.fn(),
  authorizedUploaders: jest.fn(),
  isAuthorizedIssuer: jest.fn(),
  authorizedIssuers: jest.fn(),
  getFile: jest.fn(),
  sealFile: jest.fn(),
  fileExists: jest.fn(),
  verifyFile: jest.fn(),
};
mockContractInstance.sealFile.staticCall = jest.fn();

const mockProviderInstance = {
  getSigner: jest.fn(),
  getCode: jest.fn(),
  getTransactionReceipt: jest.fn(),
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
  checkUploaderAuthorization,
  sealFileOnBlockchain,
  validateStartupConfig,
  getContractConfig,
  getNetworkConfig,
  BLOCKCHAIN_ERROR,
  VERIFICATION_STATE,
} from './utils/blockchain';
import Upload from './pages/Upload';
import Verify from './pages/Verify';
import { uploadFile, confirmTransaction, getAllFiles, verifyFile } from './utils/api';

const OWNER_WALLET = '0xd05De6dd20B362571BbaF63ad50bee542125Ac09';
const OTHER_WALLET = '0x1111111111111111111111111111111111111111';
const VALID_BYTECODE = '0x608060403f2825c6ebb3faebae34015231ba1966';

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  process.env.REACT_APP_CRYPTO_VAULT_ADDRESS = '0xB2882DB1A3eDe3342D277A6E3399afDE83150075';
  process.env.REACT_APP_CHAIN_ID = '11155111';

  ethers.BrowserProvider.mockImplementation(() => mockProviderInstance);
  ethers.Contract.mockImplementation(() => mockContractInstance);

  window.ethereum = {
    request: jest.fn(async ({ method }) => {
      if (method === 'eth_chainId') return '0xaa36a7';
      if (method === 'eth_requestAccounts') return [OWNER_WALLET];
      return null;
    }),
  };

  mockProviderInstance.getSigner.mockResolvedValue({
    getAddress: jest.fn(async () => OWNER_WALLET),
    provider: mockProviderInstance,
  });
  mockProviderInstance.getCode.mockResolvedValue(VALID_BYTECODE);
  mockContractInstance.runner.provider.getCode.mockResolvedValue(VALID_BYTECODE);
  mockContractInstance.runner.getAddress.mockResolvedValue(OWNER_WALLET);
  mockContractInstance.getOwner.mockResolvedValue(OWNER_WALLET);
  mockContractInstance.isAuthorizedUploader.mockResolvedValue(true);
  mockContractInstance.getFile.mockRejectedValue(new Error('File not found'));
  mockContractInstance.sealFile.staticCall.mockResolvedValue(undefined);
});

describe('Phase 1 Regression Suite: Blockchain Integrity & Wallet Authorization', () => {
  test('1. Authorized uploader passes authorization check', async () => {
    const auth = await checkUploaderAuthorization(OWNER_WALLET);
    expect(auth.authorized).toBe(true);
    expect(auth.isOwner).toBe(true);
  });

  test('2. Unauthorized uploader is rejected with UNAUTHORIZED_WALLET', async () => {
    mockContractInstance.isAuthorizedUploader.mockResolvedValue(false);
    mockContractInstance.runner.getAddress.mockResolvedValue(OTHER_WALLET);

    await expect(
      sealFileOnBlockchain({
        fileId: 'FILE-101',
        filename: 'doc.pdf',
        fileHash: 'a'.repeat(64),
        fileSize: 1024,
      })
    ).rejects.toMatchObject({ code: BLOCKCHAIN_ERROR.UNAUTHORIZED_WALLET });
  });

  test('3. Wrong network throws WRONG_NETWORK when user rejects chain switch', async () => {
    window.ethereum.request.mockImplementation(async ({ method }) => {
      if (method === 'eth_chainId') return '0x1';
      if (method === 'wallet_switchEthereumChain') {
        const err = new Error('User rejected');
        err.code = 4001;
        throw err;
      }
      return null;
    });

    await expect(checkUploaderAuthorization(OWNER_WALLET)).rejects.toMatchObject({
      code: BLOCKCHAIN_ERROR.WRONG_NETWORK,
    });
  });

  test('4. Wallet rejection throws WALLET_REJECTED and Upload shows Registration Failed', async () => {
    uploadFile.mockResolvedValue({
      success: true,
      fileId: 'FILE-REJECT-1',
      fileHash: 'a'.repeat(64),
      filename: 'test.txt',
      fileSize: 120,
    });
    mockContractInstance.sealFile.mockRejectedValue(Object.assign(new Error('user rejected transaction'), { code: 4001 }));

    render(<Upload walletAddress={OWNER_WALLET} onNavigate={jest.fn()} onRefresh={jest.fn()} />);
    const input = document.querySelector('input[type="file"]');
    const file = new File(['hello'], 'test.txt', { type: 'text/plain' });
    fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => expect(screen.getByText(/SECURE ON BLOCKCHAIN/i)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/SECURE ON BLOCKCHAIN/i));

    await waitFor(() => {
      expect(screen.getAllByText(/Registration Failed/i).length).toBeGreaterThan(0);
    });
    expect(screen.queryByText(/^Blockchain Sealed$/i)).not.toBeInTheDocument();
    expect(screen.getByText(/Retry Blockchain Seal/i)).toBeInTheDocument();
  });

  test('5. Successful blockchain registration confirms receipt and performs independent contract read', async () => {
    const txHash = '0x' + 'b'.repeat(64);
    const mockTx = {
      hash: txHash,
      wait: jest.fn(async () => ({ hash: txHash, blockNumber: 123456, status: 1, gasUsed: 150000n })),
    };
    mockContractInstance.sealFile.mockResolvedValue(mockTx);
    // First getFile call in preflight rejects ("File not found"), second call after tx.wait returns sealed record
    mockContractInstance.getFile
      .mockRejectedValueOnce(new Error('File not found'))
      .mockResolvedValueOnce(['FILE-OK-1', 'doc.txt', 'a'.repeat(64), 'QmCid', 100n, 1700000000n, OWNER_WALLET, false, false, '0x0']);

    const res = await sealFileOnBlockchain({
      fileId: 'FILE-OK-1',
      filename: 'doc.txt',
      fileHash: 'a'.repeat(64),
      fileSize: 100,
    });

    expect(res.success).toBe(true);
    expect(res.txHash).toBe(txHash);
    expect(res.blockNumber).toBe(123456);
    expect(res.onChainHash).toBe('a'.repeat(64));
    expect(mockContractInstance.getFile).toHaveBeenCalledTimes(2);
  });

  test('6. Failed blockchain registration (reverted receipt status 0) throws TX_FAILED', async () => {
    const txHash = '0x' + 'c'.repeat(64);
    mockContractInstance.sealFile.mockResolvedValue({
      hash: txHash,
      wait: jest.fn(async () => ({ hash: txHash, blockNumber: 123457, status: 0 })),
    });

    await expect(
      sealFileOnBlockchain({
        fileId: 'FILE-FAIL-1',
        filename: 'doc.txt',
        fileHash: 'a'.repeat(64),
        fileSize: 100,
      })
    ).rejects.toMatchObject({ code: BLOCKCHAIN_ERROR.TX_FAILED });
  });

  test('7. Duplicate unsealed document allows retry without creating duplicate DB record', async () => {
    uploadFile.mockResolvedValue({
      success: true,
      existing: true,
      fileId: 'FILE-DUP-1',
      fileHash: 'a'.repeat(64),
      filename: 'dup.txt',
      fileSize: 100,
      chainStatus: 'PENDING',
      txHash: '',
    });

    render(<Upload walletAddress={OWNER_WALLET} onNavigate={jest.fn()} onRefresh={jest.fn()} />);
    const input = document.querySelector('input[type="file"]');
    fireEvent.change(input, { target: { files: [new File(['dup'], 'dup.txt', { type: 'text/plain' })] } });
    await waitFor(() => expect(screen.getByText(/SECURE ON BLOCKCHAIN/i)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/SECURE ON BLOCKCHAIN/i));

    await waitFor(() => {
      expect(screen.getAllByText(/Pending Confirmation/i).length).toBeGreaterThan(0);
    });
    expect(screen.getByText(/Retry Blockchain Seal/i)).toBeInTheDocument();
  });

  test('8. Original document verification displays Blockchain Verified & proof fields', async () => {
    getAllFiles.mockResolvedValue({ files: [{ fileId: 'FILE-V1', filename: 'orig.txt', status: 'valid' }] });
    verifyFile.mockResolvedValue({
      success: true,
      status: 'VERIFIED',
      chainState: VERIFICATION_STATE.VERIFIED,
      isMatch: true,
      currentHash: 'a'.repeat(64),
      originalHash: 'a'.repeat(64),
      blockchainHash: 'a'.repeat(64),
      txHash: '0x' + 'd'.repeat(64),
      blockNumber: 999,
      chainTimestamp: 1700000000,
      chainOwner: OWNER_WALLET,
      contractAddress: '0xB2882DB1A3eDe3342D277A6E3399afDE83150075',
      network: 'Ethereum Sepolia Testnet',
      message: 'Blockchain Verified',
    });

    render(
      <MemoryRouter>
        <Verify walletAddress={OWNER_WALLET} onNotify={jest.fn()} />
      </MemoryRouter>
    );

    fireEvent.click(screen.getByText(/Browse Vault/i));
    await waitFor(() => expect(screen.getByText('orig.txt')).toBeInTheDocument());
    fireEvent.click(screen.getByText('orig.txt'));

    const input = document.querySelector('input[type="file"]');
    fireEvent.change(input, { target: { files: [new File(['orig'], 'orig.txt', { type: 'text/plain' })] } });
    fireEvent.click(screen.getByText(/INITIALIZE ANALYSIS SEQUENCE/i));

    await waitFor(() => {
      expect(screen.getAllByText(/Blockchain Verified/i).length).toBeGreaterThan(0);
    }, { timeout: 6000 });
    expect(screen.getByText(/#999/)).toBeInTheDocument();
    expect(screen.getByText(/View Transaction on Explorer/i)).toBeInTheDocument();
  });

  test('9. Modified document verification displays Modified Document', async () => {
    getAllFiles.mockResolvedValue({ files: [{ fileId: 'FILE-V2', filename: 'orig.txt', status: 'valid' }] });
    verifyFile.mockResolvedValue({
      success: true,
      status: 'HASH_MISMATCH',
      chainState: VERIFICATION_STATE.HASH_MISMATCH,
      isMatch: false,
      currentHash: 'b'.repeat(64),
      originalHash: 'a'.repeat(64),
      blockchainHash: 'a'.repeat(64),
      txHash: '0x' + 'd'.repeat(64),
      blockNumber: 999,
      message: 'Modified Document',
    });

    render(
      <MemoryRouter>
        <Verify walletAddress={OWNER_WALLET} onNotify={jest.fn()} />
      </MemoryRouter>
    );

    fireEvent.click(screen.getByText(/Browse Vault/i));
    await waitFor(() => expect(screen.getByText('orig.txt')).toBeInTheDocument());
    fireEvent.click(screen.getByText('orig.txt'));

    const input = document.querySelector('input[type="file"]');
    fireEvent.change(input, { target: { files: [new File(['mod'], 'mod.txt', { type: 'text/plain' })] } });
    fireEvent.click(screen.getByText(/INITIALIZE ANALYSIS SEQUENCE/i));

    await waitFor(() => {
      expect(screen.getAllByText(/Modified Document/i).length).toBeGreaterThan(0);
    }, { timeout: 6000 });
  });

  test('10. Unregistered document displays Not Registered on Blockchain', async () => {
    getAllFiles.mockResolvedValue({ files: [{ fileId: 'FILE-UNREG', filename: 'unreg.txt', status: 'pending' }] });
    verifyFile.mockResolvedValue({
      success: true,
      status: 'NOT_REGISTERED',
      chainState: VERIFICATION_STATE.NOT_REGISTERED,
      isMatch: false,
      currentHash: 'c'.repeat(64),
      message: 'Not Registered on Blockchain',
    });

    render(
      <MemoryRouter>
        <Verify walletAddress={OWNER_WALLET} onNotify={jest.fn()} />
      </MemoryRouter>
    );

    fireEvent.click(screen.getByText(/Browse Vault/i));
    await waitFor(() => expect(screen.getByText('unreg.txt')).toBeInTheDocument());
    fireEvent.click(screen.getByText('unreg.txt'));

    const input = document.querySelector('input[type="file"]');
    fireEvent.change(input, { target: { files: [new File(['x'], 'unreg.txt', { type: 'text/plain' })] } });
    fireEvent.click(screen.getByText(/INITIALIZE ANALYSIS SEQUENCE/i));

    await waitFor(() => {
      expect(screen.getAllByText(/Not Registered on Blockchain/i).length).toBeGreaterThan(0);
    }, { timeout: 6000 });
  });

  test('11. RPC unavailable is distinguished from authorization denial', async () => {
    mockContractInstance.getOwner.mockRejectedValue(new Error('failed to fetch'));
    await expect(checkUploaderAuthorization(OWNER_WALLET)).rejects.toMatchObject({
      code: BLOCKCHAIN_ERROR.RPC_UNAVAILABLE,
    });
  });

  test('12. Refresh recovery restores pending seal from localStorage and checks on-chain status', async () => {
    const txHash = '0x' + 'e'.repeat(64);
    localStorage.setItem('dp_pending_seal', JSON.stringify({
      fileId: 'FILE-REC-1',
      fileHash: 'a'.repeat(64),
      filename: 'recover.txt',
      fileSize: 50,
      txHash,
      walletAddress: OWNER_WALLET,
      state: 'PENDING',
    }));

    mockContractInstance.getFile.mockResolvedValue([
      'FILE-REC-1', 'recover.txt', 'a'.repeat(64), 'QmCid', 50n, 1700000000n, OWNER_WALLET, false, false, '0x0',
    ]);
    mockProviderInstance.getTransactionReceipt.mockResolvedValue({
      hash: txHash,
      blockNumber: 555,
      status: 1,
    });

    render(<Upload walletAddress={OWNER_WALLET} onNavigate={jest.fn()} onRefresh={jest.fn()} />);
    await waitFor(() => expect(screen.getAllByText(/Pending Confirmation/i).length).toBeGreaterThan(0));

    fireEvent.click(screen.getByText(/Check On-Chain Status/i));
    await waitFor(() => {
      expect(confirmTransaction).toHaveBeenCalledWith('FILE-REC-1', txHash);
      expect(screen.getByText(/Blockchain Sealed/i)).toBeInTheDocument();
    });
  });

  test('13. Startup config validation detects Hardhat address on Sepolia', () => {
    process.env.REACT_APP_CHAIN_ID = '11155111';
    process.env.REACT_APP_CRYPTO_VAULT_ADDRESS = '0xe7f1725E7734CE288F8367e1Bb143E90bb3F0512';
    const bad = validateStartupConfig();
    expect(bad.valid).toBe(false);

    process.env.REACT_APP_CRYPTO_VAULT_ADDRESS = '0xB2882DB1A3eDe3342D277A6E3399afDE83150075';
    const ok = validateStartupConfig();
    expect(ok.valid).toBe(true);
  });

  test('14. Production configuration reads all REACT_APP_* vars statically without localhost API fallback', () => {
    const fs = require('fs');
    const path = require('path');
    const src = fs.readFileSync(path.join(__dirname, 'utils', 'blockchain.js'), 'utf8')
      .replace(/\/\/.*$/gm, '');
    expect(src).not.toMatch(/typeof\s+process\s*!==\s*['"]undefined['"]/);
    expect(src).not.toMatch(/process\.env\[/);

    process.env.REACT_APP_CRYPTO_VAULT_ADDRESS = '0xB2882DB1A3eDe3342D277A6E3399afDE83150075';
    process.env.REACT_APP_REGISTRY_V2_ADDRESS = '0x7D602A51d6c352EDe159c1B432B4e3afEA8458DC';
    process.env.REACT_APP_FILE_REGISTRY_ADDRESS = '0x5FbDB2315678afecb367f032d93F642f64180aa3';
    process.env.REACT_APP_MERKLE_BATCH_REGISTRY_ADDRESS = '0x5FbDB2315678afecb367f032d93F642f64180aa3';
    process.env.REACT_APP_CHAIN_ID = '11155111';

    const contracts = getContractConfig();
    const net = getNetworkConfig();
    expect(contracts.cryptoVaultAddress).toBe('0xB2882DB1A3eDe3342D277A6E3399afDE83150075');
    expect(contracts.registryV2Address).toBe('0x7D602A51d6c352EDe159c1B432B4e3afEA8458DC');
    expect(contracts.fileRegistryAddress).toBe('0x5FbDB2315678afecb367f032d93F642f64180aa3');
    expect(contracts.merkleBatchRegistryAddress).toBe('0x5FbDB2315678afecb367f032d93F642f64180aa3');
    expect(net.chainIdDecimal).toBe(11155111);

    const { resolveApiBaseUrl } = jest.requireActual('./utils/api');
    const prevNodeEnv = process.env.NODE_ENV;
    const prevApi = process.env.REACT_APP_API_URL;
    try {
      process.env.NODE_ENV = 'production';
      process.env.REACT_APP_API_URL = '';
      expect(resolveApiBaseUrl()).toBe('');
      expect(validateStartupConfig().valid).toBe(false);

      process.env.REACT_APP_API_URL = 'http://localhost:5001/api';
      expect(resolveApiBaseUrl()).toBe('');
      expect(validateStartupConfig().valid).toBe(false);

      process.env.REACT_APP_API_URL = 'https://fileproof.onrender.com/api';
      expect(resolveApiBaseUrl()).toBe('https://fileproof.onrender.com');
      expect(validateStartupConfig().valid).toBe(true);
    } finally {
      process.env.NODE_ENV = prevNodeEnv;
      process.env.REACT_APP_API_URL = prevApi;
    }
  });
});
