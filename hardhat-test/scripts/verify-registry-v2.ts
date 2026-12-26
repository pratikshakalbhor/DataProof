import { network } from "hardhat";

const EXPECTED_SELECTORS = [
  "registerPersonalDocument(bytes32,string,string,uint256)",
  "issueInstitutionalCertificate(bytes32,string,string,uint256,address,string)",
  "verifyProof(bytes32)",
  "getProofByFileId(string)",
  "revokeProof(bytes32)",
  "authorizeIssuer(address,string)",
  "revokeIssuer(address)",
  "isApprovedIssuer(address)",
];

async function main() {
  const { ethers } = await network.connect();
  const net = await ethers.provider.getNetwork();
  const address = process.env.REGISTRY_V2_ADDRESS || process.argv[2];
  if (!address) {
    throw new Error("Provide contract address via REGISTRY_V2_ADDRESS env var or CLI arg");
  }

  console.log("=== DataProofRegistryV2 Read-Only Verification ===");
  console.log("Chain ID:", net.chainId.toString());
  console.log("Address:", address);

  const code = await ethers.provider.getCode(address);
  if (!code || code === "0x") {
    throw new Error(`No bytecode found at ${address}`);
  }
  console.log("Bytecode length:", code.length);

  const registry = await ethers.getContractAt("DataProofRegistryV2", address);
  const owner = await registry.getOwner();
  const ownerApproved = await registry.isApprovedIssuer(owner);
  const epoch = await registry.issuerEpoch(owner);

  for (const sig of EXPECTED_SELECTORS) {
    const sel = ethers.id(sig).slice(2, 10).toLowerCase();
    if (!code.toLowerCase().includes(sel)) {
      throw new Error(`Missing selector ${sel} for ${sig}`);
    }
  }

  console.log("Owner:", owner);
  console.log("isApprovedIssuer(owner):", ownerApproved);
  console.log("issuerEpoch(owner):", epoch.toString());
  console.log("PASS: DataProofRegistryV2 deployment verified.");
}

main().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
