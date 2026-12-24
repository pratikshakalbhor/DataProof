import { expect } from "chai";
import { network } from "hardhat";

describe("FileRegistry", function () {
  let registry: any;
  let owner: any;
  let issuer: any;
  let user: any;
  let attacker: any;
  let ethers: any;

  const HASH1 = "abc123def456";
  const HASH2 = "789ghi012jkl";
  const CID1 = "QmTestCID123";
  const CID2 = "QmTestCID456";

  beforeEach(async function () {
    const conn = await network.connect();
    ethers = conn.ethers;
    [owner, issuer, user, attacker] = await ethers.getSigners();
    const Factory = await ethers.getContractFactory("FileRegistry");
    registry = await Factory.deploy();
    await registry.waitForDeployment();
  });

  it("1. deploys successfully", async function () {
    expect(await registry.getAddress()).to.be.properAddress;
    expect(await registry.getOwner()).to.equal(owner.address);
  });

  it("2. initializes owner as authorized issuer", async function () {
    expect(await registry.isAuthorizedIssuer(owner.address)).to.equal(true);
  });

  it("3. owner can authorize an issuer", async function () {
    await registry.addIssuer(issuer.address);
    expect(await registry.isAuthorizedIssuer(issuer.address)).to.equal(true);
  });

  it("4. non-owner cannot authorize issuer", async function () {
    await expect(registry.connect(user).addIssuer(attacker.address))
      .to.be.revertedWith("Only owner allowed");
  });

  it("5. owner can revoke issuer", async function () {
    await registry.addIssuer(issuer.address);
    await registry.removeIssuer(issuer.address);
    expect(await registry.isAuthorizedIssuer(issuer.address)).to.equal(false);
  });

  it("6. authorized issuer can register certificate", async function () {
    await registry.addIssuer(issuer.address);
    await registry.connect(issuer).registerIssuerCertificate(HASH1, CID1, user.address);
    const [valid, recOwner, , , , isIssuerCert, issuerAddr] = await registry.verifyFile(HASH1);
    expect(valid).to.equal(true);
    expect(recOwner).to.equal(user.address);
    expect(isIssuerCert).to.equal(true);
    expect(issuerAddr).to.equal(user.address);
  });

  it("7. user can self-register document", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    const [valid, recOwner, ipfsCID, signer, , isIssuerCert, issuerAddr] = await registry.verifyFile(HASH1);
    expect(valid).to.equal(true);
    expect(recOwner).to.equal(user.address);
    expect(ipfsCID).to.equal(CID1);
    expect(signer).to.equal(user.address);
    expect(isIssuerCert).to.equal(false);
    expect(issuerAddr).to.equal(ethers.ZeroAddress);
  });

  it("8. verifies valid document", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    expect(await registry.fileExists(HASH1)).to.equal(true);
  });

  it("9. modified hash not found", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    expect(await registry.fileExists(HASH2)).to.equal(false);
  });

  it("10. unregistered hash returns false", async function () {
    expect(await registry.fileExists("nonexistent")).to.equal(false);
  });

  it("11. duplicate registration rejected", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    await expect(registry.connect(user).registerFile(HASH1, CID1))
      .to.be.revertedWith("File already registered");
  });

  it("12. owner can revoke", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    await registry.revokeFile(HASH1);
    expect(await registry.fileExists(HASH1)).to.equal(false);
  });

  it("13. attacker cannot revoke", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    await expect(registry.connect(attacker).revokeFile(HASH1))
      .to.be.revertedWith("Not allowed to revoke");
  });

  it("14. revoked file returns invalid", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    await registry.revokeFile(HASH1);
    const [valid] = await registry.verifyFile(HASH1);
    expect(valid).to.equal(false);
  });

  it("15. empty hash not registered", async function () {
    await expect(registry.connect(user).registerFile("", CID1))
      .to.be.revertedWith("File hash required");
  });

  it("16. owner files tracked", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    const files = await registry.getOwnerFiles(user.address);
    expect(files).to.include(HASH1);
  });

  it("17. emits FileRegistered event", async function () {
    await expect(registry.connect(user).registerFile(HASH1, CID1))
      .to.emit(registry, "FileRegistered");
  });

  it("18. non-owner cannot remove issuer", async function () {
    await expect(registry.connect(user).removeIssuer(issuer.address))
      .to.be.revertedWith("Only owner allowed");
  });

  it("19. repeated revocation rejected", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    await registry.revokeFile(HASH1);
    await expect(registry.revokeFile(HASH1))
      .to.be.revertedWith("File not found");
  });

  it("20. rejected ops preserve state", async function () {
    await registry.connect(user).registerFile(HASH1, CID1);
    try { await registry.connect(attacker).revokeFile(HASH1); } catch {}
    expect(await registry.fileExists(HASH1)).to.equal(true);
  });
});

describe("CryptoVault", function () {
  let vault: any;
  let owner: any;
  let issuer: any;
  let user: any;
  let attacker: any;
  let ethers: any;

  const FILE_ID = "FILE-001";
  const HASH = "abc123def456";
  const CID = "QmTestCID123";

  beforeEach(async function () {
    const conn = await network.connect();
    ethers = conn.ethers;
    [owner, issuer, user, attacker] = await ethers.getSigners();
    const Factory = await ethers.getContractFactory("CryptoVault");
    vault = await Factory.deploy();
    await vault.waitForDeployment();
  });

  it("deploys successfully", async function () {
    expect(await vault.getAddress()).to.be.properAddress;
    expect(await vault.getOwner()).to.equal(owner.address);
  });

  it("owner is authorized uploader and issuer", async function () {
    expect(await vault.isAuthorizedUploader(owner.address)).to.equal(true);
    expect(await vault.isAuthorizedIssuer(owner.address)).to.equal(true);
  });

  it("seals file", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    const [fileId, filename, fileHash, , , , fileOwner, isRevoked, isIssuerCert] = await vault.getFile(FILE_ID);
    expect(fileId).to.equal(FILE_ID);
    expect(filename).to.equal("test.txt");
    expect(fileHash).to.equal(HASH);
    expect(fileOwner).to.equal(owner.address);
    expect(isRevoked).to.equal(false);
    expect(isIssuerCert).to.equal(false);
  });

  it("rejects duplicate seal", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    await expect(vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000))
      .to.be.revertedWith("File already sealed");
  });

  it("verifies matching hash", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    expect(await vault.quickVerify(FILE_ID, HASH)).to.equal(true);
  });

  it("detects tampered hash", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    expect(await vault.quickVerify(FILE_ID, "tamperedhash")).to.equal(false);
  });

  it("revokes file", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    await vault.revokeFile(FILE_ID);
    const [, , , , , , , isRevoked] = await vault.getFile(FILE_ID);
    expect(isRevoked).to.equal(true);
  });

  it("rejects revoked verification", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    await vault.revokeFile(FILE_ID);
    await expect(vault.verifyFile(FILE_ID, HASH)).to.be.revertedWith("File revoked");
  });

  it("rejects unauthorized revoke", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    await expect(vault.connect(attacker).revokeFile(FILE_ID))
      .to.be.revertedWith("Not allowed to revoke");
  });

  it("rejects repeated revocation", async function () {
    await vault.sealFile(FILE_ID, "test.txt", HASH, CID, "", "", "", 1000);
    await vault.revokeFile(FILE_ID);
    await expect(vault.revokeFile(FILE_ID))
      .to.be.revertedWith("Already revoked");
  });

  it("owner can add/remove uploader", async function () {
    await vault.addUploader(user.address);
    expect(await vault.isAuthorizedUploader(user.address)).to.equal(true);
    await vault.removeUploader(user.address);
    expect(await vault.isAuthorizedUploader(user.address)).to.equal(false);
  });

  it("non-owner cannot add uploader", async function () {
    await expect(vault.connect(user).addUploader(attacker.address))
      .to.be.revertedWith("Only owner allowed");
  });
});