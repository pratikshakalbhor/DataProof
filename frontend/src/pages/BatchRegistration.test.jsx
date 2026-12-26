import React from 'react';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import '@testing-library/jest-dom';

const mockRegisterBatchOnChain = jest.fn();
const mockGetContractConfig = jest.fn();
const mockGetNetworkConfig = jest.fn();
const mockSha256File = jest.fn();

jest.mock('../utils/merkle', () => {
  const actual = jest.requireActual('../utils/merkle');
  return {
    ...actual,
    sha256File: (...args) => mockSha256File(...args),
  };
});

jest.mock('../utils/blockchain', () => ({
  registerBatchOnChain: (...args) => mockRegisterBatchOnChain(...args),
  getContractConfig: () => mockGetContractConfig(),
  getNetworkConfig: () => mockGetNetworkConfig(),
}));

jest.mock('../utils/api', () => ({
  apiClient: { post: jest.fn(async () => ({ data: { success: true } })) },
}));

import BatchRegistration from './BatchRegistration';
import { apiClient } from '../utils/api';

const WALLET = '0x1111111111111111111111111111111111111111';
const MERKLE_ADDR = '0x2222222222222222222222222222222222222222';

beforeAll(() => {
  if (!global.crypto) global.crypto = {};
  if (!global.crypto.getRandomValues) {
    global.crypto.getRandomValues = (arr) => { for (let i = 0; i < arr.length; i++) arr[i] = i + 1; return arr; };
  }
});

beforeEach(() => {
  mockRegisterBatchOnChain.mockReset();
  mockGetContractConfig.mockReset();
  mockGetNetworkConfig.mockReset();
  mockSha256File.mockReset();
  apiClient.post.mockClear();
  mockGetContractConfig.mockReturnValue({ merkleBatchRegistryAddress: MERKLE_ADDR });
  mockGetNetworkConfig.mockReturnValue({ chainIdDecimal: 11155111, chainIdHex: '0xaa36a7', name: 'Ethereum Sepolia Testnet' });
  mockRegisterBatchOnChain.mockResolvedValue({ success: true, txHash: '0x' + '1'.repeat(64), blockNumber: 123, gasUsed: '21000' });
  mockSha256File.mockImplementation(async (file) => {
    const name = String((file && file.name) || 'file');
    let out = '';
    for (let i = 0; i < 64; i++) out += ((name.charCodeAt(i % name.length) + i) % 16).toString(16);
    return out;
  });
});

test('renders batch registration page without crashing (empty state)', () => {
  render(<BatchRegistration walletAddress={WALLET} />);
  expect(screen.getByText(/Batch Registration/i)).toBeInTheDocument();
  expect(screen.getByText(/Drop multiple documents/i)).toBeInTheDocument();
});

test('connected wallet + 2 files: hashes, builds merkle root, prepares tx args, registers', async () => {
  const onNotify = jest.fn();
  const { container } = render(<BatchRegistration walletAddress={WALLET} onNotify={onNotify} />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  const files = [new File(['content-a'], 'a.txt', { type: 'text/plain' }), new File(['content-b'], 'b.txt', { type: 'text/plain' })];
  fireEvent.drop(dropZone, { dataTransfer: { files } });

  await waitFor(() => expect(screen.getByText(/Batch Preview/i)).toBeInTheDocument());
  expect(screen.getByText('a.txt')).toBeInTheDocument();
  expect(screen.getByText('b.txt')).toBeInTheDocument();
  const registerBtn = Array.from(container.querySelectorAll('button')).find(b => /Register Batch/i.test(b.textContent));
  expect(registerBtn).toBeTruthy();
  fireEvent.click(registerBtn);

  await waitFor(() => expect(mockRegisterBatchOnChain).toHaveBeenCalledTimes(1));
  const [batchId, root, docHashes, certIds, issuers] = mockRegisterBatchOnChain.mock.calls[0];
  expect(batchId).toMatch(/^0x[0-9a-f]{64}$/);
  expect(root).toMatch(/^0x[0-9a-f]{64}$/);
  expect(docHashes).toHaveLength(2);
  expect(docHashes.every((h) => /^0x[0-9a-fA-F]{64}$/.test(h))).toBe(true);
  expect(certIds).toEqual(['CERT-1', 'CERT-2']);
  expect(issuers).toEqual([WALLET, WALLET]);

  // post-confirmation is best-effort; key assertion is correct on-chain args (no null address crash)
  await waitFor(() => expect(apiClient.post).toHaveBeenCalled());
});

test('connected wallet + 3 files: complete workflow with 3 proofs/args', async () => {
  const { container } = render(<BatchRegistration walletAddress={WALLET} />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  const files = [new File(['1'], 'one.txt'), new File(['22'], 'two.txt'), new File(['333'], 'three.txt')];
  fireEvent.drop(dropZone, { dataTransfer: { files } });

  await waitFor(() => expect(screen.getByText(/Batch Preview/i)).toBeInTheDocument());
  expect(screen.getByText('one.txt')).toBeInTheDocument();
  expect(screen.getByText('two.txt')).toBeInTheDocument();
  expect(screen.getByText('three.txt')).toBeInTheDocument();

  const btn = Array.from(container.querySelectorAll('button')).find(b => /Register Batch/i.test(b.textContent));
  fireEvent.click(btn);
  await waitFor(() => expect(mockRegisterBatchOnChain).toHaveBeenCalledTimes(1));
  const [, , docHashes, certIds, issuers] = mockRegisterBatchOnChain.mock.calls[0];
  expect(docHashes).toHaveLength(3);
  expect(certIds).toHaveLength(3);
  expect(issuers).toHaveLength(3);
  expect(new Set(docHashes).size).toBe(3);
  expect(issuers.every((a) => a === WALLET)).toBe(true);
});

test('disconnected wallet: shows clear error and does not crash or call chain', async () => {
  render(<BatchRegistration walletAddress={null} />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  fireEvent.drop(dropZone, { dataTransfer: { files: [new File(['x'], 'x.txt')] } });

  await waitFor(() => expect(screen.getByText(/Connect a valid wallet/i)).toBeInTheDocument());
  expect(mockRegisterBatchOnChain).not.toHaveBeenCalled();
  expect(screen.queryByText(/Batch Preview/i)).not.toBeInTheDocument();
});

test('missing/invalid merkle contract address: shows clear error (no null address crash)', async () => {
  mockGetContractConfig.mockReturnValue({ merkleBatchRegistryAddress: '' });
  render(<BatchRegistration walletAddress={WALLET} />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  fireEvent.drop(dropZone, { dataTransfer: { files: [new File(['x'], 'x.txt')] } });

  await waitFor(() => expect(screen.getByText(/Merkle batch registry address is missing or invalid/i)).toBeInTheDocument());
  expect(mockRegisterBatchOnChain).not.toHaveBeenCalled();
});

test('missing address in item is rejected before ABI encoding (no null crash)', async () => {
  render(<BatchRegistration walletAddress={undefined} />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  fireEvent.drop(dropZone, { dataTransfer: { files: [new File(['x'], 'x.txt')] } });

  await waitFor(() => expect(screen.getByText(/Connect a valid wallet/i)).toBeInTheDocument());
  expect(mockRegisterBatchOnChain).not.toHaveBeenCalled();
});
