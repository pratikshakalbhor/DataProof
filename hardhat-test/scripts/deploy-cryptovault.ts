import { network } from "hardhat";

async function main() {
  const { ethers } = await network.connect();
  const [deployer] = await ethers.getSigners();
  const net = await ethers.provider.getNetwork();

  console.log("=== CryptoVault Sepolia deployment (CryptoVault only) ===");
  console.log("Network chainId:", net.chainId.toString());
  console.log("Deployer:", deployer.address);

  const allowLocal = process.env.ALLOW_LOCAL_CHAIN === "true";
  const isSepolia = net.chainId === 11155111n;
  const isLocal = net.chainId === 31337n || net.chainId === 1337n;
  if (!isSepolia && !(allowLocal && isLocal)) {
    throw new Error(
      `Refusing to deploy: expected Sepolia chainId 11155111 (or local 31337/1337 with ALLOW_LOCAL_CHAIN=true), got ${net.chainId.toString()}`
    );
  }

  // Constructor: no args. Sets owner=msg.sender and authorizedUploaders[msg.sender]=true.
  const CryptoVault = await ethers.getContractFactory("CryptoVault");
  const vault = await CryptoVault.deploy();
  await vault.waitForDeployment();

  const vaultAddress = await vault.getAddress();
  const deployTx = vault.deploymentTransaction();
  const receipt = await deployTx?.wait();

  // Post-deploy read-only checks
  const owner = await vault.owner();
  const deployerAuthorized = await vault.isAuthorizedUploader(deployer.address);

  console.log("CryptoVault deployed to:", vaultAddress);
  console.log("Deploy tx hash:", receipt?.hash ?? deployTx?.hash ?? "(unknown)");
  console.log("Block:", receipt?.blockNumber?.toString() ?? "(unknown)");
  console.log("owner():", owner);
  console.log("isAuthorizedUploader(deployer):", deployerAuthorized);

  const fs = await import("fs");
  const out = {
    network: isSepolia ? "sepolia" : `local-${net.chainId.toString()}`,
    chainId: Number(net.chainId),
    cryptoVault: vaultAddress,
    deployer: deployer.address,
    deployTxHash: receipt?.hash ?? deployTx?.hash ?? null,
    blockNumber: receipt?.blockNumber ?? null,
    deployedAt: new Date().toISOString(),
    previousCryptoVault: "0xE2dDa30C3E7ade74Db74DA360861B930A9A2F89e",
    note: "CryptoVault only. FileRegistry/MerkleBatchRegistry NOT redeployed. Previous contract retained for legacy record verification."
  };
  const outName = isSepolia ? "deployed-cryptovault-sepolia.json" : "deployed-cryptovault-local.json";
  fs.writeFileSync(outName, JSON.stringify(out, null, 2));
  console.log("Saved:", outName);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
