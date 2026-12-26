import React from 'react';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import '@testing-library/jest-dom';

jest.mock('../utils/merkle', () => ({
  sha256File: jest.fn(),
  buildMerkleTree: jest.fn(),
  computeLeaf: jest.fn(),
}));

jest.mock('../utils/blockchain', () => ({
  registerBatchOnChain: jest.fn(async () => ({ txHash: '0x' + '1'.repeat(64) })),
}));

jest.mock('../utils/api', () => ({
  apiClient: { post: jest.fn(async () => ({ data: { success: true } })) },
}));

import BatchRegistration from './BatchRegistration';
const merkle = require('../utils/merkle');

beforeAll(() => {
  if (!global.crypto) global.crypto = {};
  if (!global.crypto.getRandomValues) {
    global.crypto.getRandomValues = (arr) => { for (let i = 0; i < arr.length; i++) arr[i] = i; return arr; };
  }
});

beforeEach(() => {
  merkle.sha256File.mockReset().mockResolvedValue('a'.repeat(64));
  merkle.buildMerkleTree.mockReset().mockReturnValue({ root: '0x' + 'b'.repeat(64), proofs: [['0x' + 'c'.repeat(64)]] });
  merkle.computeLeaf.mockReset().mockReturnValue('0x' + 'd'.repeat(64));
});

test('renders batch registration page without crashing (empty state)', () => {
  render(<BatchRegistration walletAddress="0x1111111111111111111111111111111111111111" />);
  expect(screen.getByText(/Batch Registration/i)).toBeInTheDocument();
  expect(screen.getByText(/Drop multiple documents/i)).toBeInTheDocument();
});

test('renders hashed files safely when hash is present', async () => {
  render(<BatchRegistration walletAddress="0x1111111111111111111111111111111111111111" />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  const file = new File(['hello'], 'doc.txt', { type: 'text/plain' });
  fireEvent.drop(dropZone, { dataTransfer: { files: [file] } });

  await waitFor(() => {
    expect(screen.getByText(/Batch Preview/i)).toBeInTheDocument();
  });
  expect(screen.getByText('doc.txt')).toBeInTheDocument();
  expect(screen.getByText(/0xaaaaaaaaaaaa/i)).toBeInTheDocument();
});

test('does not crash when a file record has missing hash (incomplete data)', async () => {
  merkle.sha256File.mockResolvedValueOnce(undefined);

  render(<BatchRegistration walletAddress="0x1111111111111111111111111111111111111111" />);
  const dropZone = screen.getByText(/Drop multiple documents/i).closest('.card');
  const file = new File(['hello'], 'broken.txt', { type: 'text/plain' });
  fireEvent.drop(dropZone, { dataTransfer: { files: [file] } });

  await waitFor(() => {
    expect(screen.getByText(/Batch Preview/i)).toBeInTheDocument();
  });
  expect(screen.getByText('broken.txt')).toBeInTheDocument();
  expect(screen.getByText('N/A')).toBeInTheDocument();
});
