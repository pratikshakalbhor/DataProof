import { computeLeaf, normalizeBytes32, buildMerkleTree, sha256Bytes } from './merkle';
import { keccak256, concat } from 'ethers';

const addr = '0x1111111111111111111111111111111111111111';
const batchId = '0x' + '00'.repeat(31) + '01';
const chainId = 11155111;
const contract = '0x2222222222222222222222222222222222222222';

function norm(h) { const v = typeof h === 'string' ? h : String(h); return v.toLowerCase(); }
function hashPair(a, b) { const x = norm(a), y = norm(b); const [left, right] = x <= y ? [x, y] : [y, x]; return keccak256(concat([left, right])); }
function verify(leaf, proof, root) { let c = norm(leaf); for (const s of proof) c = hashPair(c, s); return c === norm(root); }

test('normalizeBytes32 accepts 64-char hex without 0x', () => {
  const raw = 'a'.repeat(64);
  expect(normalizeBytes32(raw, 'docHash')).toBe('0x' + 'a'.repeat(64));
});

test('normalizeBytes32 accepts already-prefixed hash and prevents double prefix', () => {
  const prefixed = '0x' + 'B'.repeat(64);
  expect(normalizeBytes32(prefixed, 'docHash')).toBe('0x' + 'b'.repeat(64));
  // double-prefix should be rejected (not silently accepted)
  expect(() => normalizeBytes32('0x0x' + 'a'.repeat(64), 'docHash')).toThrow(/32-byte/);
});

test('normalizeBytes32 rejects malformed hashes', () => {
  expect(() => normalizeBytes32('0x1234', 'docHash')).toThrow(/32-byte/);
  expect(() => normalizeBytes32('zz' + 'a'.repeat(62), 'docHash')).toThrow(/32-byte/);
  expect(() => normalizeBytes32('', 'docHash')).toThrow(/32-byte/);
  expect(() => normalizeBytes32(null, 'docHash')).toThrow(/expected hex string/);
});

test('computeLeaf accepts unprefixed and prefixed docHash identically (bytes32 normalization)', () => {
  const raw = 'c'.repeat(64);
  const prefixed = '0x' + 'c'.repeat(64);
  const a = computeLeaf(raw, 'cert-1', addr, batchId, chainId, contract);
  const b = computeLeaf(prefixed, 'cert-1', addr, batchId, chainId, contract);
  expect(a).toBe(b);
  expect(a).toMatch(/^0x[0-9a-f]{64}$/);
});

test('complete local batch workflow: 2 files (hashing, merkle root, proof verification, tx args)', () => {
  const items = Array.from({ length: 2 }, (_, i) => ({ hash: String(i + 1).repeat(64), certId: `cert-${i}` }));
  const leaves = items.map((it) => computeLeaf(it.hash, it.certId, addr, batchId, chainId, contract));
  const { root, proofs } = buildMerkleTree(leaves);
  expect(root).toMatch(/^0x[0-9a-f]{64}$/);
  expect(proofs).toHaveLength(2);
  for (let i = 0; i < leaves.length; i++) {
    expect(Array.isArray(proofs[i])).toBe(true);
    expect(verify(leaves[i], proofs[i], root)).toBe(true);
  }
  const docHashes = items.map((it) => normalizeBytes32(it.hash, 'docHash'));
  expect(docHashes).toEqual(['0x' + '11'.repeat(32), '0x' + '22'.repeat(32)]);
});

test('complete local batch workflow: 3 files (odd leaf duplication) proof verification + tx args', () => {
  const items = Array.from({ length: 3 }, (_, i) => ({ hash: String(i + 1).repeat(64), certId: `cert-${i}` }));
  const leaves = items.map((it) => computeLeaf(it.hash, it.certId, addr, batchId, chainId, contract));
  const { root, proofs } = buildMerkleTree(leaves);
  expect(root).toMatch(/^0x[0-9a-f]{64}$/);
  expect(proofs).toHaveLength(3);
  for (let i = 0; i < leaves.length; i++) {
    expect(verify(leaves[i], proofs[i], root)).toBe(true);
  }
  const docHashes = items.map((it) => normalizeBytes32(it.hash, 'docHash'));
  expect(docHashes.every((h) => /^0x[0-9a-f]{64}$/.test(h))).toBe(true);
  expect(new Set(docHashes).size).toBe(3);
});

test('sha256Bytes returns 64-char unprefixed hex', async () => {
  const subtle = global.crypto?.subtle || globalThis.crypto?.subtle;
  if (!subtle) {
    await expect(sha256Bytes(new Uint8Array([1, 2, 3]))).rejects.toBeTruthy();
    return;
  }
  const digest = await sha256Bytes(new Uint8Array([1, 2, 3]));
  expect(digest).toMatch(/^[0-9a-f]{64}$/);
});
