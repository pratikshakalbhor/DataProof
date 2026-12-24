import { expect } from "chai";
import { network } from "hardhat";
import { keccak256, toUtf8Bytes, AbiCoder, concat } from "ethers";

/**
 * OpenZeppelin-compatible Merkle tree builder (matches MerkleBatchRegistry.MerkleProof.verify).
 *
 * Convention:
 *  - leaf = keccak256(abi.encode(docHash, certId, issuer, batchId, chainId, this))
 *  - each level: pair adjacent nodes; sort each pair so smaller hash is first;
 *    parent = keccak256(concat(left, right))  [abi.encodePacked of two bytes32]
 *  - odd count at a level: duplicate the last node (hash with itself)
 *  - proof for a leaf = the sibling at each level from bottom to root
 */
function buildMerkleTree(leaves: string[]): { root: string; proofs: string[][] } {
  if (leaves.length === 0) throw new Error("empty leaves");
  const normalized = leaves.map((l) => l.toLowerCase());
  const proofs: string[][] = normalized.map(() => []);

  let level = [...normalized];            // nodes at current level
  let leafIndex = normalized.map((_, i) => i); // leaf i's index in `level`

  while (level.length > 1) {
    const isOdd = level.length % 2 === 1;
    const working = isOdd ? [...level, level[level.length - 1]] : [...level];
    const next: string[] = [];

    for (let i = 0; i < working.length; i += 2) {
      const a = working[i];
      const b = working[i + 1];
      const [left, right] = a <= b ? [a, b] : [b, a];
      next.push(keccak256(concat([left, right])));
    }

    // Record each leaf's sibling at this level, then repoint to its parent.
    for (let li = 0; li < leafIndex.length; li++) {
      const idx = leafIndex[li];
      const pairIdx = Math.floor(idx / 2);
      const siblingIdx = idx % 2 === 0 ? idx + 1 : idx - 1;
      let sibling = working[siblingIdx];
      if (sibling === undefined) sibling = working[idx]; // duplicated last node
      proofs[li].push(sibling);
      leafIndex[li] = pairIdx;
    }

    level = next;
  }

  return { root: level[0], proofs };
}

function computeLeaf(
  docHash: string,
  certId: string,
  issuer: string,
  batchId: string,
  chainId: number,
  contractAddress: string
): string {
  const coder = AbiCoder.defaultAbiCoder();
  const encoded = coder.encode(
    ["bytes32", "string", "address", "bytes32", "uint256", "address"],
    [docHash, certId, issuer, batchId, chainId, contractAddress]
  );
  return keccak256(encoded);
}

describe("MerkleBatchRegistry", function () {
  let merkle: any;
  let owner: any;
  let issuer: any;
  let user: any;
  let attacker: any;
  let ethers: any;
  let chainId: number;

  const BATCH_ID = keccak256(toUtf8Bytes("batch-test-001"));
  const CERT_PREFIX = "CERT-";

  beforeEach(async function () {
    const conn = await network.connect();
    ethers = conn.ethers;
    [owner, issuer, user, attacker] = await ethers.getSigners();
    chainId = 31337;
    const Factory = await ethers.getContractFactory("MerkleBatchRegistry");
    merkle = await Factory.deploy();
    await merkle.waitForDeployment();
    await merkle.addIssuer(issuer.address);
  });

  // ── Test 1: Authorized batch registration ──────────────────
  it("1. authorized issuer can register a batch", async function () {
    const contractAddr = await merkle.getAddress();
    const docs = [
      { docHash: keccak256(toUtf8Bytes("doc-a")), certId: "CERT-a" },
      { docHash: keccak256(toUtf8Bytes("doc-b")), certId: "CERT-b" },
    ];
    const leaves = docs.map((d) =>
      computeLeaf(d.docHash, d.certId, issuer.address, BATCH_ID, chainId, contractAddr)
    );
    const { root, proofs } = buildMerkleTree(leaves);

    const docHashes = docs.map((d) => d.docHash);
    const certIds = docs.map((d) => d.certId);
    const issuers = docs.map(() => issuer.address);

    await merkle.connect(issuer).registerBatch(BATCH_ID, root, docHashes, certIds, issuers);

    const [registered, active] = await merkle.batchExists(BATCH_ID);
    expect(registered).to.equal(true);
    expect(active).to.equal(true);

    const [bId, rootOnChain, bIssuer, , docCount, , bActive] = await merkle.getBatch(BATCH_ID);
    expect(bId).to.equal(BATCH_ID);
    expect(rootOnChain).to.equal(root);
    expect(bIssuer).to.equal(issuer.address);
    expect(docCount).to.equal(2);
    expect(bActive).to.equal(true);

    // each certificate verifies
    for (let i = 0; i < docs.length; i++) {
      const [valid, member, revoked] = await merkle.verifyCertificate(
        BATCH_ID,
        docs[i].docHash,
        docs[i].certId,
        issuer.address,
        proofs[i]
      );
      expect(valid).to.equal(true);
      expect(member).to.equal(true);
      expect(revoked).to.equal(false);
    }
  });

  // ── Test 2: Unauthorized batch registration rejection ──────
  it("2. unauthorized issuer cannot register batch", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-x"));
    const leaf = computeLeaf(docHash, "CERT-x", attacker.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await expect(
      merkle.connect(attacker).registerBatch(BATCH_ID, root, [docHash], ["CERT-x"], [attacker.address])
    ).to.be.revertedWith("Not an authorized issuer");
  });

  // ── Test 3: Valid membership proof ─────────────────────────
  it("3. valid membership proof verifies", async function () {
    const contractAddr = await merkle.getAddress();
    const docs = [
      { docHash: keccak256(toUtf8Bytes("doc-1")), certId: "CERT-1" },
      { docHash: keccak256(toUtf8Bytes("doc-2")), certId: "CERT-2" },
      { docHash: keccak256(toUtf8Bytes("doc-3")), certId: "CERT-3" },
    ];
    const leaves = docs.map((d) =>
      computeLeaf(d.docHash, d.certId, issuer.address, BATCH_ID, chainId, contractAddr)
    );
    const { root, proofs } = buildMerkleTree(leaves);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root,
      docs.map((d) => d.docHash),
      docs.map((d) => d.certId),
      docs.map(() => issuer.address)
    );

    // middle element proof
    const [valid, member, revoked] = await merkle.verifyCertificate(
      BATCH_ID, docs[1].docHash, docs[1].certId, issuer.address, proofs[1]
    );
    expect(valid).to.equal(true);
    expect(member).to.equal(true);
    expect(revoked).to.equal(false);
  });

  // ── Test 4: Incorrect document hash rejection ──────────────
  it("4. incorrect document hash fails membership", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-real"));
    const fakeHash = keccak256(toUtf8Bytes("doc-fake"));
    const leaf = computeLeaf(docHash, "CERT-r", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-r"], [issuer.address]
    );

    const [valid, , revoked] = await merkle.verifyCertificate(
      BATCH_ID, fakeHash, "CERT-r", issuer.address, []
    );
    expect(valid).to.equal(false);
    expect(revoked).to.equal(false);
  });

  // ── Test 5: Invalid proof rejection ────────────────────────
  it("5. invalid proof is rejected", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-p"));
    const leaf = computeLeaf(docHash, "CERT-p", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-p"], [issuer.address]
    );

    // garbage proof
    const badProof = [keccak256(toUtf8Bytes("not-a-proof"))];
    const [valid, member] = await merkle.verifyCertificate(
      BATCH_ID, docHash, "CERT-p", issuer.address, badProof
    );
    expect(valid).to.equal(false);
    expect(member).to.equal(false);
  });

  // ── Test 6: Wrong batch rejection ──────────────────────────
  it("6. wrong batch id rejects verification", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-wb"));
    const leaf = computeLeaf(docHash, "CERT-wb", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-wb"], [issuer.address]
    );

    const wrongBatch = keccak256(toUtf8Bytes("other-batch"));
    const [valid] = await merkle.verifyCertificate(
      wrongBatch, docHash, "CERT-wb", issuer.address, []
    );
    expect(valid).to.equal(false);
  });

  // ── Test 7: Wrong issuer rejection ─────────────────────────
  it("7. wrong issuer rejects verification", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-iss"));
    const leaf = computeLeaf(docHash, "CERT-iss", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-iss"], [issuer.address]
    );

    const [valid] = await merkle.verifyCertificate(
      BATCH_ID, docHash, "CERT-iss", attacker.address, []
    );
    expect(valid).to.equal(false);
  });

  // ── Test 8: Duplicate registration rejection ───────────────
  it("8. duplicate batch registration is rejected", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-dup"));
    const leaf = computeLeaf(docHash, "CERT-dup", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-dup"], [issuer.address]
    );

    await expect(
      merkle.connect(issuer).registerBatch(BATCH_ID, root, [docHash], ["CERT-dup"], [issuer.address])
    ).to.be.revertedWith("Duplicate batch registration");
  });

  // ── Test 9: Empty batch rejection ──────────────────────────
  it("9. empty batch registration is rejected", async function () {
    const contractAddr = await merkle.getAddress();
    await expect(
      merkle.connect(issuer).registerBatch(BATCH_ID, keccak256(toUtf8Bytes("root")), [], [], [])
    ).to.be.revertedWith("Empty batch registration");
  });

  // ── Test 10: Individual certificate revocation ─────────────
  it("10. individual certificate revocation", async function () {
    const contractAddr = await merkle.getAddress();
    const docs = [
      { docHash: keccak256(toUtf8Bytes("doc-r1")), certId: "CERT-r1" },
      { docHash: keccak256(toUtf8Bytes("doc-r2")), certId: "CERT-r2" },
    ];
    const leaves = docs.map((d) =>
      computeLeaf(d.docHash, d.certId, issuer.address, BATCH_ID, chainId, contractAddr)
    );
    const { root, proofs } = buildMerkleTree(leaves);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root,
      docs.map((d) => d.docHash),
      docs.map((d) => d.certId),
      docs.map(() => issuer.address)
    );

    // revoke first certificate
    await merkle.connect(issuer).revokeCertificate(BATCH_ID, docs[0].docHash);

    const [v1, m1, r1] = await merkle.verifyCertificate(
      BATCH_ID, docs[0].docHash, docs[0].certId, issuer.address, proofs[0]
    );
    expect(v1).to.equal(false);
    expect(m1).to.equal(true);
    expect(r1).to.equal(true);

    // second still valid
    const [v2, m2, r2] = await merkle.verifyCertificate(
      BATCH_ID, docs[1].docHash, docs[1].certId, issuer.address, proofs[1]
    );
    expect(v2).to.equal(true);
    expect(m2).to.equal(true);
    expect(r2).to.equal(false);
  });

  // ── Test 11: Entire batch revocation ───────────────────────
  it("11. entire batch revocation", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-batchrev"));
    const leaf = computeLeaf(docHash, "CERT-br", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-br"], [issuer.address]
    );

    await merkle.connect(issuer).revokeBatch(BATCH_ID);

    const [registered, active] = await merkle.batchExists(BATCH_ID);
    expect(registered).to.equal(true);
    expect(active).to.equal(false);

    const [valid] = await merkle.verifyCertificate(
      BATCH_ID, docHash, "CERT-br", issuer.address, []
    );
    expect(valid).to.equal(false);
  });

  // ── Test 12: Unauthorized revocation rejection ─────────────
  it("12. unauthorized revocation is rejected", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-unauth"));
    const leaf = computeLeaf(docHash, "CERT-ua", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-ua"], [issuer.address]
    );

    await expect(
      merkle.connect(attacker).revokeCertificate(BATCH_ID, docHash)
    ).to.be.revertedWith("Not allowed to revoke certificate");

    await expect(
      merkle.connect(attacker).revokeBatch(BATCH_ID)
    ).to.be.revertedWith("Not allowed to revoke batch");
  });

  // ── Test 13: Existing individual registration compatibility ─
  it("13. existing FileRegistry individual registration still works", async function () {
    const Factory = await ethers.getContractFactory("FileRegistry");
    const reg = await Factory.deploy();
    await reg.waitForDeployment();
    await reg.connect(user).registerFile("hash-individual", "QmCID");
    const [valid] = await reg.verifyFile("hash-individual");
    expect(valid).to.equal(true);
  });

  // ── Test 14: Single-document batch ─────────────────────────
  it("14. single-document batch", async function () {
    const contractAddr = await merkle.getAddress();
    const docHash = keccak256(toUtf8Bytes("doc-single"));
    const leaf = computeLeaf(docHash, "CERT-single", issuer.address, BATCH_ID, chainId, contractAddr);
    const { root } = buildMerkleTree([leaf]);

    await merkle.connect(issuer).registerBatch(
      BATCH_ID, root, [docHash], ["CERT-single"], [issuer.address]
    );

    const [valid, member] = await merkle.verifyCertificate(
      BATCH_ID, docHash, "CERT-single", issuer.address, []
    );
    expect(valid).to.equal(true);
    expect(member).to.equal(true);

    const [, , , , docCount] = await merkle.getBatch(BATCH_ID);
    expect(docCount).to.equal(1);
  });

  // ── Test 15: Odd and even batch sizes ──────────────────────
  it("15. odd and even batch sizes verify correctly", async function () {
    const contractAddr = await merkle.getAddress();
    for (const size of [1, 2, 3, 5, 8, 13]) {
      const batchId = keccak256(toUtf8Bytes(`batch-size-${size}`));
      const docs = Array.from({ length: size }, (_, i) => ({
        docHash: keccak256(toUtf8Bytes(`doc-${size}-${i}`)),
        certId: `CERT-${size}-${i}`,
      }));
      const leaves = docs.map((d) =>
        computeLeaf(d.docHash, d.certId, issuer.address, batchId, chainId, contractAddr)
      );
      const { root, proofs } = buildMerkleTree(leaves);

      await merkle.connect(issuer).registerBatch(
        batchId, root,
        docs.map((d) => d.docHash),
        docs.map((d) => d.certId),
        docs.map(() => issuer.address)
      );

      for (let i = 0; i < size; i++) {
        const [valid, member] = await merkle.verifyCertificate(
          batchId, docs[i].docHash, docs[i].certId, issuer.address, proofs[i]
        );
        expect(valid).to.equal(true);
        expect(member).to.equal(true);
      }

      // cleanup not needed; fresh contract per beforeEach
    }
  });
});
