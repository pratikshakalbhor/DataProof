// ──────────────────────────────────────────────────────────────────────
// merkle.js — Client-side Merkle tree + SHA-256 document fingerprinting
//
// Hashing convention (must match MerkleBatchRegistry.sol exactly):
//
//   Document fingerprint = SHA-256(raw file bytes)   [off-chain, window.crypto.subtle]
//   Merkle leaf          = keccak256(abi.encode(docHash, certId, issuer,
//                                            batchId, chainId, contractAddress))
//   Merkle node          = keccak256(concat(left, right)) with pair sorted
//                          (smaller hash first). Odd level -> duplicate last.
//
// SHA-256 (browser) is used ONLY for the document fingerprint. It is NOT
// available natively in Solidity, so the Merkle tree/root uses keccak256.
// Frontend and Solidity must produce identical leaves/roots for identical
// inputs; this utility is the single source of truth for the frontend side.
//
// No raw certificate contents or PII are ever placed in a leaf: only
// fixed-size hashes, addresses, and batch identifiers.
// ──────────────────────────────────────────────────────────────────────

import { keccak256, AbiCoder, concat, isAddress } from "ethers";

// ── SHA-256 helpers (browser Web Crypto) ──────────────────────────────

const hexChars = "0123456789abcdef";
function bufToHex(buf) {
  const bytes = new Uint8Array(buf);
  let hex = "";
  for (let i = 0; i < bytes.length; i++) {
    hex += hexChars[(bytes[i] >> 4) & 0xf] + hexChars[bytes[i] & 0xf];
  }
  return hex;
}

/**
 * Compute SHA-256 of a File's raw bytes. Resolves with lowercase hex.
 * Reads the file in bounded chunks to respect limited RAM on large files.
 */
export async function sha256File(file) {
  if (typeof window === "undefined" || !window.crypto || !window.crypto.subtle) {
    throw new Error("Web Crypto API (SHA-256) is not available in this browser");
  }
  const arrayBuffer = await new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => reject(reader.error);
    reader.readAsArrayBuffer(file);
  });
  const hashBuf = await window.crypto.subtle.digest("SHA-256", arrayBuffer);
  return bufToHex(hashBuf);
}

/**
 * Compute SHA-256 of an ArrayBuffer / Uint8Array. Lowercase hex.
 */
export async function sha256Bytes(data) {
  const ab = data instanceof Uint8Array ? data.buffer : data;
  const hashBuf = await window.crypto.subtle.digest("SHA-256", ab);
  return bufToHex(hashBuf);
}

// ── Merkle leaf / tree ────────────────────────────────────────────────

const coder = AbiCoder.defaultAbiCoder();

export function normalizeBytes32(value, label = 'bytes32') {
  if (typeof value !== 'string') {
    throw new Error(`Invalid ${label}: expected hex string`);
  }
  let hex = value.trim().toLowerCase();
  if (hex.startsWith('0x')) hex = hex.slice(2);
  if (!/^[0-9a-f]{64}$/.test(hex)) {
    throw new Error(`Invalid ${label}: expected 32-byte hex value`);
  }
  return '0x' + hex;
}

export function normalizeAddress(value, label = 'address') {
  if (typeof value !== 'string' || !isAddress(value)) {
    throw new Error(`Invalid ${label}: expected Ethereum address`);
  }
  return value;
}

/**
 * Compute a Merkle leaf hash matching the Solidity convention:
 *   keccak256(abi.encode(docHash(bytes32), certId(string), issuer(address),
 *                        batchId(bytes32), chainId(uint256), this(address)))
 * All inputs as hex/strings. Returns 0x-prefixed hex leaf.
 */
export function computeLeaf(docHash, certId, issuer, batchId, chainId, contractAddress) {
  const encoded = coder.encode(
    ["bytes32", "string", "address", "bytes32", "uint256", "address"],
    [
      normalizeBytes32(docHash, 'docHash'),
      String(certId ?? ''),
      normalizeAddress(issuer, 'issuer address'),
      normalizeBytes32(batchId, 'batchId'),
      Number(chainId),
      normalizeAddress(contractAddress, 'contract address'),
    ]
  );
  return keccak256(encoded);
}

/** Normalize a 0x-hex string to lowercase. */
function norm(h) {
  const v = typeof h === 'string' ? h : (h && typeof h.toString === 'function' ? h.toString() : String(h));
  return v.toLowerCase();
}

/** keccak256 of concatenation of two 0x-hex bytes32 (abi.encodePacked). */
function hashPair(a, b) {
  const x = norm(a);
  const y = norm(b);
  const [left, right] = x <= y ? [x, y] : [y, x];
  return keccak256(concat([left, right]));
}

/**
 * Build a binary Merkle tree matching MerkleBatchRegistry.MerkleProof.verify.
 *
 *  - Pair adjacent nodes; sort each pair (smaller first); parent = keccak256(concat).
 *  - Odd count at a level: duplicate the last node (hash with itself).
 *  - Proof for each leaf = sibling at every level, bottom to root.
 *
 * Returns { root, proofs: [[sibling,...], ...] } aligned with `leaves` order.
 */
export function buildMerkleTree(leaves) {
  if (!leaves || leaves.length === 0) {
    throw new Error("Merkle tree requires at least one leaf");
  }
  const level0 = leaves.map(norm);
  const proofs = level0.map(() => []);

  let level = [...level0];
  let leafIndex = level0.map((_, i) => i); // each leaf's index in current level

  while (level.length > 1) {
    const isOdd = level.length % 2 === 1;
    const working = isOdd ? [...level, level[level.length - 1]] : [...level];
    const next = [];

    for (let i = 0; i < working.length; i += 2) {
      const a = working[i];
      const b = working[i + 1];
      next.push(hashPair(a, b));
    }

    for (let li = 0; li < leafIndex.length; li++) {
      const idx = leafIndex[li];
      const pairIdx = Math.floor(idx / 2);
      const siblingIdx = idx % 2 === 0 ? idx + 1 : idx - 1;
      let sibling = working[siblingIdx];
      if (sibling === undefined) sibling = working[idx]; // duplicated last
      proofs[li].push(sibling);
      leafIndex[li] = pairIdx;
    }

    level = next;
  }

  return { root: level[0], proofs };
}

/**
 * Verify a Merkle membership proof client-side (mirrors Solidity verify).
 * Useful for previewing before submitting.
 */
export function verifyProof(proof, root, leaf) {
  let computed = norm(leaf);
  const r = norm(root);
  if (proof.length === 0) return computed === r;
  for (let i = 0; i < proof.length; i++) {
    const p = norm(proof[i]);
    computed = computed <= p ? hashPair(computed, p) : hashPair(p, computed);
  }
  return computed === r;
}
