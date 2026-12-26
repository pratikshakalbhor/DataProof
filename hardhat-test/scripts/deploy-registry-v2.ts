import { network } from "hardhat";
import fs from "fs";
import path from "path";

async function main() {
  const { ethers } = await network.connect();
  const net = await ethers.provider.getNetwork();
  const [deployer] = await ethers.getSigners();

  console.log("=== DataProofRegistryV2 Deployment ===");
  console.log("Network:", net.name, "| Chain ID:", net.chainId.toString());
  console.log("Deployer:", deployer.address);

  const Factory = await ethers.getContractFactory("DataProofRegistryV2");
  const registry = await Factory.deploy();
  await registry.waitForDeployment();

  const address = await registry.getAddress();
  const tx = registry.deploymentTransaction();
  const receipt = tx ? await tx.wait() : null;

  console.log("DataProofRegistryV2 deployed to:", address);
  console.log("Deploy TX:", tx?.hash || "unknown", "| Block:", receipt?.blockNumber || 0);

  const record = {
    network: net.chainId === 11155111n ? "sepolia" : net.name,
    chainId: Number(net.chainId),
    registryV2: address,
    deployer: deployer.address,
    deployTxHash: tx?.hash || "",
    blockNumber: receipt?.blockNumber || 0,
    deployedAt: new Date().toISOString(),
  };

  const outFile = `deployed-registry-v2-${record.network}.json`;
  fs.writeFileSync(outFile, JSON.stringify(record, null, 2));
  console.log("Saved deployment metadata to:", outFile);

  // Sync ABI to go-backend/abi/DataProofRegistryV2.json if present
  const artifactPath = path.join("artifacts", "contracts", "DataProofRegistryV2.sol", "DataProofRegistryV2.json");
  const backendAbiPath = path.join("..", "go-backend", "abi", "DataProofRegistryV2.json");
  if (fs.existsSync(artifactPath) && fs.existsSync(path.dirname(backendAbiPath))) {
    const art = JSON.parse(fs.readFileSync(artifactPath, "utf8"));
    fs.writeFileSync(backendAbiPath, JSON.stringify(art.abi));
    console.log("Synchronized ABI to:", backendAbiPath);
  }
}

main().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
