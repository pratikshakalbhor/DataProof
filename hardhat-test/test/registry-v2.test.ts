import { expect } from "chai";
import { network } from "hardhat";

describe("DataProofRegistryV2", function () {
  let registry: any;
  let owner: any;
  let issuer: any;
  let walletA: any;
  let walletB: any;
  let ethers: any;

  const HASH_1 = "0x" + "a".repeat(64);
  const HASH_2 = "0x" + "b".repeat(64);
  const CID_1 = "QmTestV2CID1";

  beforeEach(async function () {
    const conn = await network.connect();
    ethers = conn.ethers;
    [owner, issuer, walletA, walletB] = await ethers.getSigners();
    const Factory = await ethers.getContractFactory("DataProofRegistryV2");
    registry = await Factory.deploy();
    await registry.waitForDeployment();
  });

  it("1. two independent ordinary wallets can self-register identical files without admin approval", async function () {
    await registry.connect(walletA).registerPersonalDocument(HASH_1, "FILE-A1", CID_1, 1024);
    await registry.connect(walletB).registerPersonalDocument(HASH_1, "FILE-B1", CID_1, 1024);

    const pidA = await registry.computeProofId(HASH_1, walletA.address, 0);
    const pidB = await registry.computeProofId(HASH_1, walletB.address, 0);
    expect(pidA).to.not.equal(pidB);

    const [existsA, docHashA, regA, issuerA, modeA, revokedA] = await registry.verifyProof(pidA);
    expect(existsA).to.equal(true);
    expect(docHashA).to.equal(HASH_1);
    expect(regA).to.equal(walletA.address);
    expect(issuerA).to.equal(ethers.ZeroAddress);
    expect(modeA).to.equal(0);
    expect(revokedA).to.equal(false);

    const [existsB, , regB] = await registry.verifyProof(pidB);
    expect(existsB).to.equal(true);
    expect(regB).to.equal(walletB.address);
  });

  it("2. duplicate registration per wallet and mode is rejected", async function () {
    await registry.connect(walletA).registerPersonalDocument(HASH_1, "FILE-DUP-1", CID_1, 500);
    await expect(
      registry.connect(walletA).registerPersonalDocument(HASH_1, "FILE-DUP-2", CID_1, 500)
    ).to.be.revertedWith("Duplicate registration for wallet and mode");
  });

  it("3. public personal registration never blocks institutional issuance of identical hash", async function () {
    await registry.connect(walletA).registerPersonalDocument(HASH_1, "FILE-PUB-1", CID_1, 100);
    await registry.authorizeIssuer(issuer.address, "Acme University");
    await registry
      .connect(issuer)
      .issueInstitutionalCertificate(HASH_1, "FILE-INST-1", CID_1, 100, walletB.address, "CERT-001");

    const instPid = await registry.computeProofId(HASH_1, issuer.address, 1);
    const [exists, docHash, reg, iss, mode, revoked, issuerActive] = await registry.verifyProof(instPid);
    expect(exists).to.equal(true);
    expect(docHash).to.equal(HASH_1);
    expect(reg).to.equal(issuer.address);
    expect(iss).to.equal(issuer.address);
    expect(mode).to.equal(1);
    expect(revoked).to.equal(false);
    expect(issuerActive).to.equal(true);
  });

  it("4. unauthorized wallet cannot issue institutional certificate or impersonate issuer", async function () {
    await expect(
      registry
        .connect(walletA)
        .issueInstitutionalCertificate(HASH_2, "FILE-UNAUTH", CID_1, 100, walletB.address, "CERT-FAKE")
    ).to.be.revertedWith("Not an approved issuer");
  });

  it("5. revocation marks proof revoked and unauthorized wallet cannot revoke", async function () {
    await registry.connect(walletA).registerPersonalDocument(HASH_1, "FILE-REV-1", CID_1, 100);
    const pid = await registry.computeProofId(HASH_1, walletA.address, 0);

    await expect(registry.connect(walletB).revokeProof(pid)).to.be.revertedWith("Not authorized to revoke");

    await registry.connect(walletA).revokeProof(pid);
    const [exists, , , , , revoked] = await registry.verifyProof(pid);
    expect(exists).to.equal(true);
    expect(revoked).to.equal(true);
  });

  it("6. revoking an issuer marks institutional certificates as issuerActive=false", async function () {
    await registry.authorizeIssuer(issuer.address, "Beta Institute");
    await registry
      .connect(issuer)
      .issueInstitutionalCertificate(HASH_2, "FILE-INST-2", CID_1, 200, walletA.address, "CERT-002");
    const pid = await registry.computeProofId(HASH_2, issuer.address, 1);

    await registry.revokeIssuer(issuer.address);
    const [exists, , , , , revoked, issuerActive] = await registry.verifyProof(pid);
    expect(exists).to.equal(true);
    expect(revoked).to.equal(false);
    expect(issuerActive).to.equal(false);

    // Unauthorized while revoked
    await expect(
      registry
        .connect(issuer)
        .issueInstitutionalCertificate(HASH_1, "FILE-INST-REV", CID_1, 200, walletA.address, "CERT-REV")
    ).to.be.revertedWith("Not an approved issuer");

    // Reauthorization increments issuer epoch: old pre-revocation certs remain inactive,
    // while newly issued certs (with a new docHash) are active.
    await registry.authorizeIssuer(issuer.address, "Beta Institute Reauthorized");
    const [, , , , , , oldCertActiveAfterReauth] = await registry.verifyProof(pid);
    expect(oldCertActiveAfterReauth).to.equal(false);

    await registry
      .connect(issuer)
      .issueInstitutionalCertificate(HASH_1, "FILE-INST-REAUTH", CID_1, 200, walletA.address, "CERT-REAUTH");
    const newPid = await registry.computeProofId(HASH_1, issuer.address, 1);
    const [, , , , , , newCertActive] = await registry.verifyProof(newPid);
    expect(newCertActive).to.equal(true);
  });

  it("7. another wallet cannot interfere with registration using the same fileId", async function () {
    await registry.connect(walletA).registerPersonalDocument(HASH_1, "SHARED-FILE-ID", CID_1, 100);
    // Wallet B using the exact same fileId succeeds independently
    await registry.connect(walletB).registerPersonalDocument(HASH_2, "SHARED-FILE-ID", CID_1, 200);

    const [pidA, docA, regA] = await registry.getProofByFileIdAndRegistrant("SHARED-FILE-ID", walletA.address, 0);
    const [pidB, docB, regB] = await registry.getProofByFileIdAndRegistrant("SHARED-FILE-ID", walletB.address, 0);
    expect(pidA).to.not.equal(pidB);
    expect(docA).to.equal(HASH_1);
    expect(regA).to.equal(walletA.address);
    expect(docB).to.equal(HASH_2);
    expect(regB).to.equal(walletB.address);

    // Same wallet + same mode reusing the same fileId is still rejected
    await expect(
      registry.connect(walletA).registerPersonalDocument(HASH_2, "SHARED-FILE-ID", CID_1, 100)
    ).to.be.revertedWith("File ID already registered for wallet and mode");
  });
});
